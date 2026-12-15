package parser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAccountsOrigin = "https://accounts.google.com"
	defaultDPVPath        = "/devicephoneverification/_/DevicePhoneVerificationUi"
	defaultPhoneUA        = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.7 Mobile/15E148 Safari/604.1"
	browserInfoPayload    = "[9,2,2,[null,1792,828],[null,720,414],[0,0,null,0],[1,2,1]]"
	maxBodyBytes          = 4 << 20 // 4 MiB safety cap for HTML / RPC responses
)

var defaultLadder = []int{3000, 12000, 5000, 5000, 10000, 10000, 15000, 20000, 20000, 25000, 40000, 55000, 70000}

var (
	reBeginURL = regexp.MustCompile(`(?:https?|intent)://[^"'\s<>\]\)]+?/devicephoneverification/begin\?[^"'\s<>\]\),]+`)
	reDS0      = regexp.MustCompile(`AF_initDataCallback\(\{key:\s*['"]ds:0['"][^}]*data:\[([^\]]*)\]`)
	reQuoted   = regexp.MustCompile(`"([^"]+)"`)
	reWIZData  = regexp.MustCompile(`window\.WIZ_global_data\s*=\s*\{`)
	rePhone    = regexp.MustCompile(`^\+?\d{3,20}$`)
)

// Result is what a submitted verification link resolves to.
type Result struct {
	Phone   string   // 收件号码（短号如 96831 / 244444 或手机号，去掉空格与横线）
	Content string   // 要发送的短信正文（原样保留）
	Session *Session // 保活会话，用于后台异步轮询 YDtwf 与 wcuxue 收尾
}

// Error is a permanent link-level failure reason shown directly to clients and admins.
type Error struct{ Reason string }

func (e *Error) Error() string { return e.Reason }

// VerifyStatus describes the outcome of background YDtwf polling + wcuxue completion.
type VerifyStatus string

const (
	VerifyOK      VerifyStatus = "ok"
	VerifyInvalid VerifyStatus = "invalid"
	VerifyTimeout VerifyStatus = "timeout"
	VerifyAborted VerifyStatus = "aborted"
)

// Session holds the authenticated __Host-GAPS HTTP session created during Parse
// so the server can continue polling YDtwf and finalize with wcuxue.
type Session struct {
	client     *http.Client
	transport  *http.Transport
	origin     string
	dpvUI      string
	ua         string
	at         string
	fsid       string
	bl         string
	dsh        string
	token      string
	uuid       string
	checksum   string
	ladder     []int
	proxyLabel string
}

// Close releases idle HTTP connections held by the session.
func (s *Session) Close() {
	if s != nil && s.transport != nil {
		s.transport.CloseIdleConnections()
	}
}

// ProxyLabel returns a redacted label of the proxy used by this session (empty if direct).
func (s *Session) ProxyLabel() string {
	if s == nil {
		return ""
	}
	return s.proxyLabel
}

// PollOnce performs a single YDtwf poll.
// Returns (statusCode, arrived, invalid, err).
func (s *Session) PollOnce(ctx context.Context) (arrived bool, invalid bool, err error) {
	status, payload, err := callRPC(ctx, s.client, s.origin, s.dpvUI, s.ua,
		s.at, s.fsid, s.bl, s.dsh,
		"YDtwf", []any{s.uuid, s.checksum, s.dsh, nil, nil, s.token}, "verify")
	if err != nil {
		return false, false, err
	}
	if status >= 500 || status == http.StatusTooManyRequests {
		return false, false, fmt.Errorf("YDtwf HTTP %d", status)
	}
	if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
		return false, true, nil
	}
	arr, ok := payload.([]any)
	if !ok || len(arr) == 0 {
		return false, false, fmt.Errorf("YDtwf unexpected payload (HTTP %d)", status)
	}
	code, ok := toInt(arr[0])
	if !ok {
		return false, false, fmt.Errorf("YDtwf non-numeric state")
	}
	switch code {
	case 2:
		return true, false, nil
	case 3:
		return false, true, nil
	default:
		return false, false, nil
	}
}

// Complete calls wcuxue to finalize verification once YDtwf reports arrival ([2]).
func (s *Session) Complete(ctx context.Context) error {
	status, _, err := callRPC(ctx, s.client, s.origin, s.dpvUI, s.ua,
		s.at, s.fsid, s.bl, s.dsh,
		"wcuxue", []any{s.token}, "success")
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("wcuxue HTTP %d", status)
	}
	return nil
}

// WaitAndComplete polls YDtwf following Google's backoff ladder until the SMS arrives
// (then calls wcuxue), the session becomes invalid, shouldStop returns true, or ctx expires.
func (s *Session) WaitAndComplete(ctx context.Context, shouldStop func(context.Context) bool) (VerifyStatus, time.Duration, error) {
	defer s.Close()

	start := time.Now()
	ladder := s.ladder
	if len(ladder) == 0 {
		ladder = defaultLadder
	}

	for i := 0; ; i++ {
		delayMs := ladder[min(i, len(ladder)-1)]
		if delayMs <= 0 {
			delayMs = 3000
		}
		timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return VerifyTimeout, time.Since(start), nil
			}
			return VerifyAborted, time.Since(start), nil
		case <-timer.C:
		}

		if shouldStop != nil && shouldStop(ctx) {
			return VerifyAborted, time.Since(start), nil
		}

		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		arrived, invalid, err := s.PollOnce(reqCtx)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				if errors.Is(ctx.Err(), context.DeadlineExceeded) {
					return VerifyTimeout, time.Since(start), nil
				}
				return VerifyAborted, time.Since(start), nil
			}
			// Transient network / 5xx blip: keep polling on the ladder until ctx deadline.
			continue
		}
		if invalid {
			return VerifyInvalid, time.Since(start), nil
		}
		if arrived {
			finCtx, finCancel := context.WithTimeout(ctx, 15*time.Second)
			finErr := s.Complete(finCtx)
			finCancel()
			return VerifyOK, time.Since(start), finErr
		}
	}
}

// Client executes the Google device phone verification link parser.
// Zero value uses the real Google endpoints with direct/env proxy networking.
type Client struct {
	AccountsOrigin string // defaults to https://accounts.google.com
	PhoneUA        string // defaults to iPhone Safari UA
	ProxyURL       string // optional http/https/socks5/socks5h proxy URL
}

// Parse resolves one submitted link directly (or via standard HTTP(S)_PROXY env vars).
// A *Error means the link itself is bad (fail immediately); any other error is temporary
// (network, timeout, 5xx) and should be retried on the next round.
func Parse(ctx context.Context, rawURL string) (Result, error) {
	return (&Client{}).Parse(ctx, rawURL)
}

// ParseWithProxy resolves one submitted link through the given proxy URL (empty = direct/env).
func ParseWithProxy(ctx context.Context, rawURL, proxyURL string) (Result, error) {
	return (&Client{ProxyURL: proxyURL}).Parse(ctx, rawURL)
}

// Parse runs Steps 1–7 from 短信方案.md and returns the SMS phone, verbatim content,
// and an active Session ready for background YDtwf polling + wcuxue completion.
func (c *Client) Parse(ctx context.Context, rawURL string) (Result, error) {
	link := strings.TrimSpace(rawURL)
	if link == "" {
		return Result{}, &Error{Reason: "链接格式不正确"}
	}
	parsedIn, err := url.Parse(link)
	if err != nil || (parsedIn.Scheme != "http" && parsedIn.Scheme != "https" && parsedIn.Scheme != "intent") || parsedIn.Host == "" {
		return Result{}, &Error{Reason: "链接格式不正确"}
	}

	origin := strings.TrimRight(c.AccountsOrigin, "/")
	if origin == "" {
		origin = defaultAccountsOrigin
	}
	dpvUI := origin + defaultDPVPath
	ua := c.PhoneUA
	if ua == "" {
		ua = defaultPhoneUA
	}

	tr, err := NewTransport(c.ProxyURL)
	if err != nil {
		return Result{}, fmt.Errorf("init proxy transport: %w", err)
	}
	// Close the transport on any failure or when no Session is returned.
	keepTransport := false
	defer func() {
		if !keepTransport {
			tr.CloseIdleConnections()
		}
	}()

	// Step 1: Resolve short link → normalized begin URL using an independent client (no cookies carried into begin).
	beginURL, err := resolveBeginURL(ctx, tr, origin, ua, link)
	if err != nil {
		return Result{}, err
	}

	// Step 2: Brand-new cookie jar for begin → initiate (__Host-GAPS continuity starts here).
	jar, err := cookiejar.New(nil)
	if err != nil {
		return Result{}, err
	}
	httpClient := &http.Client{
		Transport: tr,
		Jar:       jar,
		Timeout:   20 * time.Second,
	}

	initHTML, initStatus, err := getInitiatePage(ctx, httpClient, ua, beginURL)
	if err != nil {
		return Result{}, err
	}
	if initStatus >= 500 || initStatus == http.StatusTooManyRequests {
		return Result{}, fmt.Errorf("begin HTTP %d", initStatus)
	}
	if initStatus >= 400 {
		return Result{}, &Error{Reason: "链接已失效"}
	}
	if strings.Contains(strings.ToLower(initHTML), "used too many times") {
		return Result{}, &Error{Reason: "设备验证次数过多"}
	}

	token, gd, err := parseInitiateHTML(initHTML, beginURL)
	if err != nil {
		return Result{}, err
	}

	// Step 3: MypxBd (select verification channel; handle modacintro if returned).
	st, p, err := callRPC(ctx, httpClient, origin, dpvUI, ua,
		gd.at, gd.fsid, gd.bl, gd.dsh,
		"MypxBd", []any{token, gd.dsh, 0, nil, nil, 1, nil, nil, "browser"}, "initiate")
	if err != nil {
		return Result{}, err
	}
	if st >= 500 || st == http.StatusTooManyRequests {
		return Result{}, fmt.Errorf("MypxBd HTTP %d", st)
	}
	if st >= 400 {
		return Result{}, &Error{Reason: "链接解析失败"}
	}
	if isSingleString(p, "modacintro") {
		st, _, err = callRPC(ctx, httpClient, origin, dpvUI, ua,
			gd.at, gd.fsid, gd.bl, gd.dsh,
			"MypxBd", []any{token, gd.dsh, 0, nil, 1, nil, nil, nil, "browser"}, "initiate")
		if err != nil {
			return Result{}, err
		}
		if st >= 500 || st == http.StatusTooManyRequests {
			return Result{}, fmt.Errorf("MypxBd2 HTTP %d", st)
		}
		if st >= 400 {
			return Result{}, &Error{Reason: "链接解析失败"}
		}
	}

	// Step 4: yIUmVe (obtain session uuid).
	st, p, err = callRPC(ctx, httpClient, origin, dpvUI, ua,
		gd.at, gd.fsid, gd.bl, gd.dsh,
		"yIUmVe", []any{nil, nil, token}, "consent")
	if err != nil {
		return Result{}, err
	}
	if st >= 500 || st == http.StatusTooManyRequests {
		return Result{}, fmt.Errorf("yIUmVe HTTP %d", st)
	}
	if st >= 400 {
		return Result{}, &Error{Reason: "链接解析失败"}
	}
	uuid := sliceString(p, 1)
	if uuid == "" {
		return Result{}, &Error{Reason: "链接解析失败"}
	}

	// Step 5: browserinfo (mobile self-reported viewport/touch info).
	if err := postBrowserInfo(ctx, httpClient, origin, dpvUI, ua, gd.at, gd.fsid, gd.bl); err != nil {
		return Result{}, err
	}

	// Step 6: MTflnb (obtain target short code / phone number + verbatim SMS content).
	st, p, err = callRPC(ctx, httpClient, origin, dpvUI, ua,
		gd.at, gd.fsid, gd.bl, gd.dsh,
		"MTflnb", []any{uuid, "en", gd.dsh, "v2", "US", 15}, "consent")
	if err != nil {
		return Result{}, err
	}
	if st >= 500 || st == http.StatusTooManyRequests {
		return Result{}, fmt.Errorf("MTflnb HTTP %d", st)
	}
	if st >= 400 {
		return Result{}, &Error{Reason: "链接解析失败"}
	}
	rawPhone := sliceString(p, 0)
	content := sliceString(p, 1)

	phone := normalizePhone(rawPhone)
	if !rePhone.MatchString(phone) {
		return Result{}, &Error{Reason: "号码格式不正确"}
	}
	if strings.TrimSpace(content) == "" {
		return Result{}, &Error{Reason: "未找到短信内容"}
	}

	// Step 7: JjY9N (obtain checksum + polling backoff ladder for background YDtwf/wcuxue).
	var sess *Session
	st, p, err = callRPC(ctx, httpClient, origin, dpvUI, ua,
		gd.at, gd.fsid, gd.bl, gd.dsh,
		"JjY9N", []any{token}, "verify")
	if err == nil && st < 400 {
		if checksum := sliceString(p, 2); checksum != "" {
			ladder := parseLadder(p)
			sess = &Session{
				client:     httpClient,
				transport:  tr,
				origin:     origin,
				dpvUI:      dpvUI,
				ua:         ua,
				at:         gd.at,
				fsid:       gd.fsid,
				bl:         gd.bl,
				dsh:        gd.dsh,
				token:      token,
				uuid:       uuid,
				checksum:   checksum,
				ladder:     ladder,
				proxyLabel: MaskProxyURL(c.ProxyURL),
			}
			keepTransport = true
		}
	}

	return Result{
		Phone:   phone,
		Content: content,
		Session: sess,
	}, nil
}

func resolveBeginURL(ctx context.Context, tr *http.Transport, origin, ua, link string) (string, error) {
	if strings.Contains(link, "/devicephoneverification/begin?") {
		return normalizeBeginURL(link, origin)
	}

	c0 := &http.Client{
		Transport: tr,
		Timeout:   15 * time.Second,
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", &Error{Reason: "链接格式不正确"}
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := c0.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return "", err
	}

	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return "", fmt.Errorf("shortlink HTTP %d", resp.StatusCode)
	}
	if resp.Request != nil && resp.Request.URL != nil && strings.Contains(resp.Request.URL.Path, "/shorturl/error") {
		return "", &Error{Reason: "链接已失效"}
	}
	if resp.StatusCode >= 400 {
		return "", &Error{Reason: "链接已失效"}
	}

	html := string(bodyBytes)
	if strings.Contains(strings.ToLower(html), "used too many times") {
		return "", &Error{Reason: "设备验证次数过多"}
	}
	return extractBeginURL(html, origin)
}

func unescapeJSURL(u string) string {
	r := strings.NewReplacer(
		`\u003d`, "=",
		`\u003D`, "=",
		`\u0026`, "&",
		`\/`, "/",
		`&amp;`, "&",
	)
	return r.Replace(u)
}

func extractBeginURL(html, origin string) (string, error) {
	m := reBeginURL.FindString(html)
	if m == "" {
		return "", &Error{Reason: "链接已失效"}
	}
	return normalizeBeginURL(m, origin)
}

func normalizeBeginURL(raw, origin string) (string, error) {
	u := strings.TrimSpace(raw)
	if idx := strings.Index(u, "&quot;"); idx >= 0 {
		u = u[:idx]
	}
	u = unescapeJSURL(u)
	if strings.HasPrefix(u, "intent://") {
		u = "https://" + strings.TrimPrefix(u, "intent://")
	}
	if idx := strings.Index(u, "#Intent;"); idx >= 0 {
		u = u[:idx]
	}
	_, rawQuery, ok := strings.Cut(u, "?")
	if !ok || rawQuery == "" {
		return "", &Error{Reason: "链接格式不正确"}
	}
	// Preserve the query string verbatim without re-encoding (短信方案.md §3.2).
	return origin + "/devicephoneverification/begin?" + rawQuery, nil
}

func getInitiatePage(ctx context.Context, client *http.Client, ua, beginURL string) (string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, beginURL, nil)
	if err != nil {
		return "", 0, &Error{Reason: "链接格式不正确"}
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Dest", "document")

	resp, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return "", resp.StatusCode, err
	}
	return string(bodyBytes), resp.StatusCode, nil
}

type wizParams struct {
	at   string
	fsid string
	bl   string
	dsh  string
}

func parseInitiateHTML(html, beginURL string) (string, wizParams, error) {
	m := reDS0.FindStringSubmatch(html)
	raw0 := ""
	if len(m) > 1 {
		raw0 = strings.TrimSpace(m[1])
	}
	token := raw0
	if qm := reQuoted.FindStringSubmatch(raw0); len(qm) > 1 {
		token = qm[1]
	}
	if token == "" || token == "9" || token == "3" {
		return "", wizParams{}, &Error{Reason: "链接已失效"}
	}

	gd, err := extractWIZGlobalData(html)
	if err != nil {
		return "", wizParams{}, &Error{Reason: "链接已失效"}
	}

	at := anyToString(gd["SNlM0e"])
	fsid := anyToString(gd["FdrFJe"])
	bl := anyToString(gd["cfb2h"])
	dsh := anyToString(gd["Qzxixc"])
	if dsh == "" {
		if u, err := url.Parse(beginURL); err == nil {
			dsh = u.Query().Get("dsh")
		}
	}
	if at == "" || fsid == "" || bl == "" || dsh == "" {
		return "", wizParams{}, &Error{Reason: "链接已失效"}
	}

	return token, wizParams{at: at, fsid: fsid, bl: bl, dsh: dsh}, nil
}

func extractWIZGlobalData(html string) (map[string]any, error) {
	loc := reWIZData.FindStringIndex(html)
	if loc == nil {
		return nil, errors.New("WIZ_global_data not found")
	}
	// loc[1]-1 points directly at the opening '{'.
	dec := json.NewDecoder(strings.NewReader(html[loc[1]-1:]))
	dec.UseNumber()
	var gd map[string]any
	if err := dec.Decode(&gd); err != nil {
		return nil, err
	}
	return gd, nil
}

func callRPC(ctx context.Context, client *http.Client, origin, dpvUI, ua, at, fsid, bl, dsh, rpc string, inner []any, source string) (int, any, error) {
	innerBytes, err := json.Marshal(inner)
	if err != nil {
		return 0, nil, err
	}
	tag := "1"
	if rpc == "MypxBd" || rpc == "MTflnb" || rpc == "YDtwf" {
		tag = "generic"
	}
	// f.req MUST be 3-layer nested: [[[rpc, innerJSON, null, tag]]] (短信方案.md §4 Rule 1).
	freqBytes, err := json.Marshal([][][]any{{{rpc, string(innerBytes), nil, tag}}})
	if err != nil {
		return 0, nil, err
	}

	reqID := 100000 + rand.IntN(900000)
	endpoint := fmt.Sprintf(
		"%s/data/batchexecute?rpcids=%s&source-path=%%2Fdevicephoneverification%%2F%s&f.sid=%s&bl=%s&hl=en&_reqid=%d&rt=c",
		dpvUI, url.QueryEscape(rpc), url.QueryEscape(source), url.QueryEscape(fsid), url.QueryEscape(bl), reqID,
	)

	form := url.Values{}
	form.Set("f.req", string(freqBytes))
	form.Set("at", at)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	dshHeader, _ := json.Marshal([]string{dsh})
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	req.Header.Set("X-Same-Domain", "1")
	req.Header.Set("X-Goog-Ext-391502476-Jspb", string(dshHeader))
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Dest", "empty")

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	payload := parseRPCResponse(string(bodyBytes), rpc)
	return resp.StatusCode, payload, nil
}

func postBrowserInfo(ctx context.Context, client *http.Client, origin, dpvUI, ua, at, fsid, bl string) error {
	reqID := 100000 + rand.IntN(900000)
	endpoint := fmt.Sprintf(
		"%s/browserinfo?f.sid=%s&bl=%s&hl=en&_reqid=%d&rt=j",
		dpvUI, url.QueryEscape(fsid), url.QueryEscape(bl), reqID,
	)
	form := url.Values{}
	form.Set("f.req", browserInfoPayload)
	form.Set("at", at)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	req.Header.Set("X-Same-Domain", "1")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Dest", "empty")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("browserinfo HTTP %d", resp.StatusCode)
	}
	return nil
}

func parseRPCResponse(text, wantRPC string) any {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, `[["wrb.fr"`) {
			continue
		}
		var rows [][]any
		dec := json.NewDecoder(bytes.NewBufferString(line))
		dec.UseNumber()
		if err := dec.Decode(&rows); err != nil {
			continue
		}
		for _, row := range rows {
			if len(row) < 3 {
				continue
			}
			kind, _ := row[0].(string)
			rpcName, _ := row[1].(string)
			innerStr, _ := row[2].(string)
			if kind == "wrb.fr" && rpcName == wantRPC && innerStr != "" {
				var payload any
				dec2 := json.NewDecoder(strings.NewReader(innerStr))
				dec2.UseNumber()
				if err := dec2.Decode(&payload); err == nil {
					return payload
				}
			}
		}
	}
	return nil
}

func normalizePhone(s string) string {
	r := strings.NewReplacer(" ", "", "-", "", "\t", "", "\r", "", "\n", "")
	return r.Replace(strings.TrimSpace(s))
}

func sliceString(v any, idx int) string {
	arr, ok := v.([]any)
	if !ok || idx < 0 || idx >= len(arr) {
		return ""
	}
	s, _ := arr[idx].(string)
	return s
}

func isSingleString(v any, want string) bool {
	arr, ok := v.([]any)
	if !ok || len(arr) != 1 {
		return false
	}
	s, ok := arr[0].(string)
	return ok && s == want
}

func parseLadder(v any) []int {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return append([]int(nil), defaultLadder...)
	}
	raw, ok := arr[0].([]any)
	if !ok || len(raw) == 0 {
		return append([]int(nil), defaultLadder...)
	}
	out := make([]int, 0, len(raw))
	for _, item := range raw {
		if n, ok := toInt(item); ok && n > 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return append([]int(nil), defaultLadder...)
	}
	return out
}

func anyToString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatInt(int64(x), 10)
	default:
		return ""
	}
}

func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case json.Number:
		n, err := x.Int64()
		return int(n), err == nil
	case float64:
		return int(x), true
	case int:
		return x, true
	default:
		return 0, false
	}
}

package parser

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func wrbResponse(rpc string, payload any) string {
	inner, _ := json.Marshal(payload)
	row := [][]any{{"wrb.fr", rpc, string(inner), nil, nil, nil, "generic"}}
	line, _ := json.Marshal(row)
	return fmt.Sprintf(")]}'\n\n%d\n%s\n25\n[[\"e\",4,null,null,206]]\n", len(line), string(line))
}

func TestParseFullChainAndVerification(t *testing.T) {
	const (
		wantDSH      = "S1612004572:1797270922396996"
		wantToken    = "ACai2WC7TwONplDJWbL_s5TG7OGlwYN0RcjXnavbHjIzSJCh6yEZzlHTGxqgxnk0"
		wantAT       = "AHfVCRe51_gFvYOGXJR7KYXCTRy2:1797270940237"
		wantFSID     = "-7718241086124368471"
		wantBL       = "boq_identityfrontendauthuiserver_20261208.02_p2"
		wantUUID     = "a1e3479e-d67d-44cb-9cc8-e633db1c69f2"
		wantPhone    = "96831"
		wantMsg      = "Send this message without editing. (faZSEDgcSEFA)"
		wantChecksum = "85EBrHiszRzFg3Ptepyjeg~~"
		wantCookie   = "1:session-gaps-token"
	)

	var (
		mypxCount   atomic.Int32
		browserHits atomic.Int32
		ydtwfCount  atomic.Int32
		wcuxueHits  atomic.Int32
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/verify/GYTnE2wN":
			http.Redirect(w, r, "/shorturl?ns=1&sc=GYTnE2wN", http.StatusFound)
			return

		case "/shorturl":
			// Simulate accounts.link.google + JS-escaped \u003d / \u0026 inside HTML data-p with &quot;.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<div data-p="%%.@.&quot;https://accounts.link.google/signin/devicephoneverification/begin?flow\u003dbrowser\u0026dsh\u003d%s\u0026plt\u003dAKgnsbtXYZ\u0026hl\u003den&quot;,true]"></div>`, wantDSH)
			return

		case "/devicephoneverification/begin":
			if r.Header.Get("Cookie") != "" {
				t.Errorf("begin request must not carry cookies from shorturl step, got %q", r.Header.Get("Cookie"))
			}
			http.SetCookie(w, &http.Cookie{Name: "__Host-GAPS", Value: wantCookie, Path: "/"})
			http.Redirect(w, r, "/devicephoneverification/initiate?"+r.URL.RawQuery, http.StatusFound)
			return

		case "/devicephoneverification/initiate":
			c, err := r.Cookie("__Host-GAPS")
			if err != nil || c.Value != wantCookie {
				t.Errorf("initiate missing __Host-GAPS cookie: %v", err)
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<html><script>
window.WIZ_global_data = {"SNlM0e":%q,"FdrFJe":%s,"cfb2h":%q,"Qzxixc":%q};
AF_initDataCallback({key: 'ds:0', hash: '1', data:[%q], sideChannel: {}});
</script></html>`, wantAT, wantFSID, wantBL, wantDSH, wantToken)
			return

		case defaultDPVPath + "/browserinfo":
			c, err := r.Cookie("__Host-GAPS")
			if err != nil || c.Value != wantCookie {
				t.Errorf("browserinfo missing __Host-GAPS cookie")
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("browserinfo parse form: %v", err)
			}
			if r.FormValue("at") != wantAT {
				t.Errorf("browserinfo wrong at: %q", r.FormValue("at"))
			}
			browserHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(")]}'\n[]"))
			return

		case defaultDPVPath + "/data/batchexecute":
			c, err := r.Cookie("__Host-GAPS")
			if err != nil || c.Value != wantCookie {
				t.Errorf("rpc %s missing __Host-GAPS cookie", r.URL.Query().Get("rpcids"))
			}
			if got := r.Header.Get("X-Goog-Ext-391502476-Jspb"); got != fmt.Sprintf("[%q]", wantDSH) {
				t.Errorf("wrong dsh header: %q", got)
			}
			if err := r.ParseForm(); err != nil {
				t.Fatalf("parse form: %v", err)
			}
			if r.FormValue("at") != wantAT {
				t.Errorf("wrong at: %q", r.FormValue("at"))
			}
			// Verify 3-layer f.req nesting.
			var freq [][][]any
			if err := json.Unmarshal([]byte(r.FormValue("f.req")), &freq); err != nil || len(freq) != 1 || len(freq[0]) != 1 || len(freq[0][0]) != 4 {
				t.Fatalf("f.req is not 3-layer nested: %s", r.FormValue("f.req"))
			}
			rpc := r.URL.Query().Get("rpcids")
			tag, _ := freq[0][0][3].(string)
			switch rpc {
			case "MypxBd":
				if tag != "generic" {
					t.Errorf("MypxBd expected tag generic, got %q", tag)
				}
				if mypxCount.Add(1) == 1 {
					// Trigger modacintro retry path!
					_, _ = w.Write([]byte(wrbResponse("MypxBd", []any{"modacintro"})))
				} else {
					_, _ = w.Write([]byte(wrbResponse("MypxBd", []any{"consent"})))
				}
			case "yIUmVe":
				if tag != "1" {
					t.Errorf("yIUmVe expected tag 1, got %q", tag)
				}
				_, _ = w.Write([]byte(wrbResponse("yIUmVe", []any{false, wantUUID, 1, "", 15, "US", []any{}})))
			case "MTflnb":
				if tag != "generic" {
					t.Errorf("MTflnb expected tag generic, got %q", tag)
				}
				_, _ = w.Write([]byte(wrbResponse("MTflnb", []any{wantPhone, wantMsg})))
			case "JjY9N":
				if tag != "1" {
					t.Errorf("JjY9N expected tag 1, got %q", tag)
				}
				// Use tiny backoff ladder (10ms) for fast test.
				_, _ = w.Write([]byte(wrbResponse("JjY9N", []any{[]int{10, 10}, wantUUID, wantChecksum, "", 1})))
			case "YDtwf":
				if tag != "generic" {
					t.Errorf("YDtwf expected tag generic, got %q", tag)
				}
				if ydtwfCount.Add(1) == 1 {
					_, _ = w.Write([]byte(wrbResponse("YDtwf", []any{1})))
				} else {
					_, _ = w.Write([]byte(wrbResponse("YDtwf", []any{2})))
				}
			case "wcuxue":
				if tag != "1" {
					t.Errorf("wcuxue expected tag 1, got %q", tag)
				}
				wcuxueHits.Add(1)
				_, _ = w.Write([]byte(wrbResponse("wcuxue", []any{[]any{}, nil, 1})))
			default:
				t.Fatalf("unexpected rpc %q", rpc)
			}
			return
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var steps []string
	client := &Client{
		AccountsOrigin: srv.URL,
		TaskID:         99,
		OnStep: func(l StepLog) {
			steps = append(steps, l.Step)
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := client.Parse(ctx, srv.URL+"/verify/GYTnE2wN")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if res.Phone != wantPhone {
		t.Errorf("phone = %q, want %q", res.Phone, wantPhone)
	}
	if res.Content != wantMsg {
		t.Errorf("content = %q, want %q", res.Content, wantMsg)
	}
	if res.Session == nil {
		t.Fatal("expected non-nil Session for YDtwf polling")
	}
	if mypxCount.Load() != 2 {
		t.Errorf("MypxBd calls = %d, want 2 (modacintro retry)", mypxCount.Load())
	}
	if browserHits.Load() != 1 {
		t.Errorf("browserinfo calls = %d, want 1", browserHits.Load())
	}

	rep := res.Session.WaitAndComplete(ctx, nil, nil)
	if rep.WcuxueError != "" {
		t.Fatalf("WaitAndComplete wcuxue error: %v", rep.WcuxueError)
	}
	if rep.Status != VerifyOK {
		t.Errorf("verify status = %q, want %q", rep.Status, VerifyOK)
	}
	if rep.Polls != 2 {
		t.Errorf("report polls = %d, want 2", rep.Polls)
	}
	if ydtwfCount.Load() != 2 {
		t.Errorf("YDtwf calls = %d, want 2", ydtwfCount.Load())
	}
	if wcuxueHits.Load() != 1 {
		t.Errorf("wcuxue calls = %d, want 1", wcuxueHits.Load())
	}
	wantSteps := []string{"shorturl", "begin", "MypxBd", "MypxBd2", "yIUmVe", "browserinfo", "MTflnb", "JjY9N", "YDtwf", "YDtwf", "wcuxue"}
	if strings.Join(steps, ",") != strings.Join(wantSteps, ",") {
		t.Errorf("captured steps = %v, want %v", steps, wantSteps)
	}
}

func TestParseDirectBeginURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/devicephoneverification/begin":
			fmt.Fprint(w, `<html><script>
window.WIZ_global_data = {"SNlM0e":"at1","FdrFJe":"123","cfb2h":"bl1","Qzxixc":"S1:2"};
AF_initDataCallback({key: 'ds:0', hash: '1', data:["tok1"], sideChannel: {}});
</script></html>`)
		case defaultDPVPath + "/browserinfo":
			w.WriteHeader(http.StatusOK)
		case defaultDPVPath + "/data/batchexecute":
			switch r.URL.Query().Get("rpcids") {
			case "MypxBd":
				_, _ = w.Write([]byte(wrbResponse("MypxBd", []any{"consent"})))
			case "yIUmVe":
				_, _ = w.Write([]byte(wrbResponse("yIUmVe", []any{false, "uuid-1", 1, "", 15, "US", []any{}})))
			case "MTflnb":
				_, _ = w.Write([]byte(wrbResponse("MTflnb", []any{"244444", "Send this message without editing. (Bel6dHC3kc9m)"})))
			case "JjY9N":
				_, _ = w.Write([]byte(wrbResponse("JjY9N", []any{[]int{10}, "uuid-1", "chk1", "", 1})))
			}
		}
	}))
	defer srv.Close()

	client := &Client{AccountsOrigin: srv.URL}
	res, err := client.Parse(context.Background(), "https://accounts.link.google/signin/devicephoneverification/begin?flow=browser&dsh=S1:2&plt=abc&hl=en")
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	defer res.Session.Close()
	if res.Phone != "244444" {
		t.Errorf("phone = %q, want 244444", res.Phone)
	}
	if !strings.Contains(res.Content, "Bel6dHC3kc9m") {
		t.Errorf("unexpected content: %q", res.Content)
	}
}

func TestParseErrorCases(t *testing.T) {
	tests := []struct {
		name      string
		rawURL    string // empty means use mock server URL
		handler   http.HandlerFunc
		wantPerm  bool
		wantCause string
	}{
		{
			name:      "invalid url",
			rawURL:    "not-a-url",
			wantPerm:  true,
			wantCause: "链接格式不正确",
		},
		{
			name: "shorturl redirected to error",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/shorturl/error" {
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("expired"))
					return
				}
				http.Redirect(w, r, "/shorturl/error", http.StatusFound)
			},
			wantPerm:  true,
			wantCause: "链接已失效",
		},
		{
			name: "plt expired ds:0=[9]",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/verify/used":
					_, _ = w.Write([]byte(`<a href="https://accounts.link.google/signin/devicephoneverification/begin?flow=browser&dsh=S1:2&plt=old&hl=en"></a>`))
				case "/devicephoneverification/begin":
					_, _ = w.Write([]byte(`window.WIZ_global_data = {"SNlM0e":"at1","FdrFJe":"1","cfb2h":"bl","Qzxixc":"S1:2"}; AF_initDataCallback({key: 'ds:0', hash: '1', data:[9], errorHasStatus: true});`))
				}
			},
			wantPerm:  true,
			wantCause: "链接已失效",
		},
		{
			name: "dsh used too many times",
			handler: func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/verify/used":
					_, _ = w.Write([]byte(`"https://accounts.link.google/signin/devicephoneverification/begin?flow=browser&dsh=S1:2&plt=old&hl=en"`))
				case "/devicephoneverification/begin":
					_, _ = w.Write([]byte(`<html>The device or phone number you used when you scanned the QR code has been used too many times for verification</html>`))
				}
			},
			wantPerm:  true,
			wantCause: "设备验证次数过多",
		},
		{
			name: "transient 502 error is retryable",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadGateway)
			},
			wantPerm: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var srv *httptest.Server
			target := tc.rawURL
			origin := ""
			if tc.handler != nil {
				srv = httptest.NewServer(tc.handler)
				defer srv.Close()
				origin = srv.URL
				if target == "" {
					target = srv.URL + "/verify/used"
				}
			}
			c := &Client{AccountsOrigin: origin}
			_, err := c.Parse(context.Background(), target)
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			var pe *Error
			isPerm := errors.As(err, &pe)
			if isPerm != tc.wantPerm {
				t.Fatalf("permanent = %v (err=%v), want %v", isPerm, err, tc.wantPerm)
			}
			if tc.wantPerm && pe.Reason != tc.wantCause {
				t.Errorf("reason = %q, want %q", pe.Reason, tc.wantCause)
			}
		})
	}
}

func TestExtractBeginURLVariants(t *testing.T) {
	origin := "https://accounts.google.com"
	cases := []struct {
		name string
		html string
		want string
	}{
		{
			name: "data-p html quot + js escape",
			html: `data-p="%.@.&quot;https://accounts.link.google/signin/devicephoneverification/begin?flow\u003dbrowser\u0026dsh\u003dS1612004572:123\u0026plt\u003dAKgns\u0026hl\u003den&quot;,true]"`,
			want: "https://accounts.google.com/devicephoneverification/begin?flow=browser&dsh=S1612004572:123&plt=AKgns&hl=en",
		},
		{
			name: "intent url with suffix",
			html: `location="intent://accounts.link.google/signin/devicephoneverification/begin?flow=ios&dsh=S1:2&plt=XYZ&hl=en#Intent;scheme=https;end"`,
			want: "https://accounts.google.com/devicephoneverification/begin?flow=ios&dsh=S1:2&plt=XYZ&hl=en",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractBeginURL(tc.html, origin)
			if err != nil {
				t.Fatalf("extractBeginURL error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWaitAndCompleteSessionInvalid(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			name: "fallback state [3, null, 1]",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(wrbResponse("YDtwf", []any{3, nil, 1})))
			},
		},
		{
			name: "HTTP 401 invalidates session immediately",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`[["er",null,null,null,null,401]]`))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()

			tr, _ := NewTransport("")
			sess := &Session{
				client:    &http.Client{Transport: tr, Timeout: 5 * time.Second},
				transport: tr,
				origin:    srv.URL,
				dpvUI:     srv.URL + defaultDPVPath,
				ua:        defaultPhoneUA,
				at:        "at",
				fsid:      "1",
				bl:        "bl",
				dsh:       "S1:2",
				token:     "tok",
				uuid:      "u",
				checksum:  "chk",
				ladder:    []int{10},
			}
			rep := sess.WaitAndComplete(context.Background(), nil, nil)
			if rep.Status != VerifyInvalid {
				t.Errorf("status = %q, want %q", rep.Status, VerifyInvalid)
			}
		})
	}
}

func TestProxyValidationMaskAndPicker(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:7890",
		"https://proxy.example.com:8443",
		"socks5://user:secret@10.0.0.1:1080",
		"socks5h://10.0.0.2:1080",
	}
	for _, raw := range valid {
		if _, err := ValidateProxyURL(raw); err != nil {
			t.Errorf("ValidateProxyURL(%q) failed: %v", raw, err)
		}
	}
	invalid := []string{"", "ftp://1.2.3.4:21", "http://onlyhost", "127.0.0.1:7890"}
	for _, raw := range invalid {
		if _, err := ValidateProxyURL(raw); err == nil {
			t.Errorf("ValidateProxyURL(%q) expected error, got nil", raw)
		}
	}

	if got := MaskProxyURL("socks5://alice:supersecret@1.2.3.4:1080"); got != "socks5://alice:%2A%2A%2A@1.2.3.4:1080" && got != "socks5://alice:***@1.2.3.4:1080" {
		t.Errorf("MaskProxyURL unexpected: %q", got)
	}

	var p ProxyPicker
	if p.Pick(nil) != "" {
		t.Errorf("empty pool should return empty string")
	}
	pool := []string{"http://a:1", "socks5://b:2"}
	if p.Pick(pool) != "http://a:1" || p.Pick(pool) != "socks5://b:2" || p.Pick(pool) != "http://a:1" {
		t.Errorf("round-robin picker order mismatch")
	}
}

// newMockGoogleChainServer creates a mock server for the full 9-step flow and counts every request it receives.
func newMockGoogleChainServer(t *testing.T, targetHits *atomic.Int32) *httptest.Server {
	t.Helper()
	const (
		dsh    = "S1612004572:1797270922396996"
		token  = "tok-proxy-test"
		at     = "at-proxy-test"
		fsid   = "-7718241086124368471"
		bl     = "boq_test"
		uuid   = "uuid-proxy-test"
		cookie = "1:gaps-proxy"
	)
	var ydtwfCount atomic.Int32

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		switch r.URL.Path {
		case "/verify/PROXY1":
			http.Redirect(w, r, "/shorturl?ns=1&sc=PROXY1", http.StatusFound)
		case "/shorturl":
			fmt.Fprintf(w, `<div data-p="%%.@.&quot;https://accounts.link.google/signin/devicephoneverification/begin?flow\u003dbrowser\u0026dsh\u003d%s\u0026plt\u003dPLT1\u0026hl\u003den&quot;,true]"></div>`, dsh)
		case "/devicephoneverification/begin":
			http.SetCookie(w, &http.Cookie{Name: "__Host-GAPS", Value: cookie, Path: "/"})
			http.Redirect(w, r, "/devicephoneverification/initiate?"+r.URL.RawQuery, http.StatusFound)
		case "/devicephoneverification/initiate":
			if c, err := r.Cookie("__Host-GAPS"); err != nil || c.Value != cookie {
				t.Errorf("initiate missing cookie")
			}
			fmt.Fprintf(w, `<html><script>window.WIZ_global_data = {"SNlM0e":%q,"FdrFJe":%s,"cfb2h":%q,"Qzxixc":%q};AF_initDataCallback({key: 'ds:0', hash: '1', data:[%q], sideChannel: {}});</script></html>`,
				at, fsid, bl, dsh, token)
		case defaultDPVPath + "/browserinfo":
			if c, err := r.Cookie("__Host-GAPS"); err != nil || c.Value != cookie {
				t.Errorf("browserinfo missing cookie")
			}
			w.WriteHeader(http.StatusOK)
		case defaultDPVPath + "/data/batchexecute":
			if c, err := r.Cookie("__Host-GAPS"); err != nil || c.Value != cookie {
				t.Errorf("rpc %s missing cookie", r.URL.Query().Get("rpcids"))
			}
			switch r.URL.Query().Get("rpcids") {
			case "MypxBd":
				_, _ = w.Write([]byte(wrbResponse("MypxBd", []any{"consent"})))
			case "yIUmVe":
				_, _ = w.Write([]byte(wrbResponse("yIUmVe", []any{false, uuid, 1, "", 15, "US", []any{}})))
			case "MTflnb":
				_, _ = w.Write([]byte(wrbResponse("MTflnb", []any{"96831", "Send this message without editing. (PROXY123456)"})))
			case "JjY9N":
				_, _ = w.Write([]byte(wrbResponse("JjY9N", []any{[]int{10}, uuid, "chk-proxy", "", 1})))
			case "YDtwf":
				if ydtwfCount.Add(1) == 1 {
					_, _ = w.Write([]byte(wrbResponse("YDtwf", []any{1})))
				} else {
					_, _ = w.Write([]byte(wrbResponse("YDtwf", []any{2})))
				}
			case "wcuxue":
				_, _ = w.Write([]byte(wrbResponse("wcuxue", []any{[]any{}, nil, 1})))
			}
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestParseFullChainViaHTTPProxy(t *testing.T) {
	var targetHits, proxyHits atomic.Int32
	target := newMockGoogleChainServer(t, &targetHits)
	defer target.Close()

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:secret"))
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Proxy-Authorization"); got != wantAuth {
			t.Errorf("HTTP proxy wrong auth: got %q, want %q", got, wantAuth)
			http.Error(w, "proxy auth required", http.StatusProxyAuthRequired)
			return
		}
		proxyHits.Add(1)

		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		outReq.Header = r.Header.Clone()
		outReq.Header.Del("Proxy-Authorization")

		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vv := range resp.Header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer proxySrv.Close()

	proxyURL := strings.Replace(proxySrv.URL, "http://", "http://alice:secret@", 1)
	client := &Client{AccountsOrigin: target.URL, ProxyURL: proxyURL}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := client.Parse(ctx, target.URL+"/verify/PROXY1")
	if err != nil {
		t.Fatalf("Parse via HTTP proxy failed: %v", err)
	}
	if res.Phone != "96831" || !strings.Contains(res.Content, "PROXY123456") {
		t.Fatalf("unexpected parse result: %+v", res)
	}
	rep := res.Session.WaitAndComplete(ctx, nil, nil)
	if rep.WcuxueError != "" || rep.Status != VerifyOK {
		t.Fatalf("WaitAndComplete via HTTP proxy failed: %+v", rep)
	}

	// Every single request across all 9 steps (2 shorturl + 2 begin/initiate + 5 RPC/browserinfo + 2 YDtwf + 1 wcuxue = 12) must traverse the proxy.
	if targetHits.Load() < 12 {
		t.Fatalf("expected >= 12 target hits, got %d", targetHits.Load())
	}
	if proxyHits.Load() != targetHits.Load() {
		t.Fatalf("proxy leak detected: proxyHits=%d, targetHits=%d", proxyHits.Load(), targetHits.Load())
	}
}

func TestParseFullChainViaSOCKS5Proxy(t *testing.T) {
	var targetHits, socksDials atomic.Int32
	target := newMockGoogleChainServer(t, &targetHits)
	defer target.Close()

	// Real minimal RFC 1928 + RFC 1929 SOCKS5 proxy server with username/password auth.
	// Intercepts virtual host "mock.google.test" and tunnels it to target.Listener.Addr(),
	// so any request that bypassed SOCKS5 would fail DNS resolution!
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen socks5: %v", err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleTestSOCKS5(t, conn, target.Listener.Addr().String(), &socksDials)
		}
	}()

	virtualOrigin := "http://mock.google.test:8080"
	proxyURL := fmt.Sprintf("socks5://bob:pass123@%s", ln.Addr().String())
	client := &Client{AccountsOrigin: virtualOrigin, ProxyURL: proxyURL}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	res, err := client.Parse(ctx, virtualOrigin+"/verify/PROXY1")
	if err != nil {
		t.Fatalf("Parse via SOCKS5 proxy failed: %v", err)
	}
	if res.Phone != "96831" || !strings.Contains(res.Content, "PROXY123456") {
		t.Fatalf("unexpected parse result: %+v", res)
	}
	rep := res.Session.WaitAndComplete(ctx, nil, nil)
	if rep.WcuxueError != "" || rep.Status != VerifyOK {
		t.Fatalf("WaitAndComplete via SOCKS5 proxy failed: %+v", rep)
	}
	if socksDials.Load() == 0 {
		t.Fatalf("expected SOCKS5 proxy to dial connections, got 0")
	}
	if targetHits.Load() < 12 {
		t.Fatalf("expected >= 12 target hits via SOCKS5, got %d", targetHits.Load())
	}
}

func handleTestSOCKS5(t *testing.T, c net.Conn, realTargetAddr string, dials *atomic.Int32) {
	defer c.Close()
	buf := make([]byte, 260)

	// 1. Greeting: VER(5), NMETHODS, METHODS...
	if _, err := io.ReadFull(c, buf[:2]); err != nil || buf[0] != 5 {
		return
	}
	nMethods := int(buf[1])
	if _, err := io.ReadFull(c, buf[:nMethods]); err != nil {
		return
	}
	// Require username/password auth (method 0x02).
	_, _ = c.Write([]byte{5, 2})

	// 2. RFC 1929 auth: VER(1), ULEN, UNAME, PLEN, PASSWD
	if _, err := io.ReadFull(c, buf[:2]); err != nil || buf[0] != 1 {
		return
	}
	uLen := int(buf[1])
	if _, err := io.ReadFull(c, buf[:uLen]); err != nil {
		return
	}
	user := string(buf[:uLen])
	if _, err := io.ReadFull(c, buf[:1]); err != nil {
		return
	}
	pLen := int(buf[0])
	if _, err := io.ReadFull(c, buf[:pLen]); err != nil {
		return
	}
	pass := string(buf[:pLen])
	if user != "bob" || pass != "pass123" {
		_, _ = c.Write([]byte{1, 1})
		t.Errorf("SOCKS5 bad creds: %q:%q", user, pass)
		return
	}
	_, _ = c.Write([]byte{1, 0})

	// 3. Request: VER(5), CMD(1=CONNECT), RSV(0), ATYP, DST.ADDR, DST.PORT
	if _, err := io.ReadFull(c, buf[:4]); err != nil || buf[0] != 5 || buf[1] != 1 {
		return
	}
	var dstHost string
	switch buf[3] {
	case 1: // IPv4
		if _, err := io.ReadFull(c, buf[:4]); err != nil {
			return
		}
		dstHost = net.IP(buf[:4]).String()
	case 3: // Domain (verifies remote DNS resolution!)
		if _, err := io.ReadFull(c, buf[:1]); err != nil {
			return
		}
		dLen := int(buf[0])
		if _, err := io.ReadFull(c, buf[:dLen]); err != nil {
			return
		}
		dstHost = string(buf[:dLen])
	default:
		return
	}
	if _, err := io.ReadFull(c, buf[:2]); err != nil {
		return
	}
	dstPort := binary.BigEndian.Uint16(buf[:2])
	if dstHost != "mock.google.test" || dstPort != 8080 {
		t.Errorf("SOCKS5 unexpected target %s:%d", dstHost, dstPort)
		return
	}

	upstream, err := net.DialTimeout("tcp", realTargetAddr, 3*time.Second)
	if err != nil {
		_, _ = c.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer upstream.Close()
	dials.Add(1)

	_, _ = c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})

	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(upstream, c); done <- struct{}{} }()
	go func() { _, _ = io.Copy(c, upstream); done <- struct{}{} }()
	<-done
}

func TestProxyConnectivityProbe(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("User-agent: *\n"))
	}))
	defer target.Close()

	// 1) Direct probe OK.
	res := testProxyTarget(context.Background(), "", target.URL+"/robots.txt")
	if !res.OK || res.StatusCode != http.StatusOK {
		t.Fatalf("direct probe failed: %+v", res)
	}

	// 2) HTTP proxy auth failure -> 407.
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("u:p"))
	httpProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != wantAuth {
			http.Error(w, "auth required", http.StatusProxyAuthRequired)
			return
		}
		outReq, _ := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, nil)
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer httpProxy.Close()

	badURL := strings.Replace(httpProxy.URL, "http://", "http://u:wrong@", 1)
	res = testProxyTarget(context.Background(), badURL, target.URL+"/robots.txt")
	if res.OK || !strings.Contains(res.Error, "鉴权失败") {
		t.Fatalf("expected auth failure, got: %+v", res)
	}

	// 3) HTTP proxy valid auth -> OK.
	goodURL := strings.Replace(httpProxy.URL, "http://", "http://u:p@", 1)
	res = testProxyTarget(context.Background(), goodURL, target.URL+"/robots.txt")
	if !res.OK || res.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP proxy OK, got: %+v", res)
	}

	// 4) Invalid proxy format -> clean error.
	res = testProxyTarget(context.Background(), "ftp://1.2.3.4:21", target.URL+"/robots.txt")
	if res.OK || res.Error == "" {
		t.Fatalf("expected format error, got: %+v", res)
	}

	// 5) SOCKS5 proxy -> OK.
	var dials atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen socks5: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleTestSOCKS5(t, conn, target.Listener.Addr().String(), &dials)
		}
	}()
	socksURL := fmt.Sprintf("socks5://bob:pass123@%s", ln.Addr().String())
	res = testProxyTarget(context.Background(), socksURL, "http://mock.google.test:8080/robots.txt")
	if !res.OK || res.StatusCode != http.StatusOK || dials.Load() == 0 {
		t.Fatalf("expected SOCKS5 probe OK, got: %+v (dials=%d)", res, dials.Load())
	}
}

func TestParseRPCResponseNonLeadingWrb(t *testing.T) {
	body := ")]}'\n\n80\n[[\"di\",32],[\"wrb.fr\",\"YDtwf\",\"[2]\",null,null,null,\"generic\"]]\n"
	p := parseRPCResponse(body, "YDtwf")
	arr, ok := p.([]any)
	if !ok || len(arr) != 1 {
		t.Fatalf("unexpected parsed payload: %#v", p)
	}
	if n, ok := toInt(arr[0]); !ok || n != 2 {
		t.Fatalf("got %v, want 2", arr[0])
	}
}

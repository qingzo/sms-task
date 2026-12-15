package parser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

	client := &Client{AccountsOrigin: srv.URL}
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

	status, _, err := res.Session.WaitAndComplete(ctx, nil)
	if err != nil {
		t.Fatalf("WaitAndComplete error: %v", err)
	}
	if status != VerifyOK {
		t.Errorf("verify status = %q, want %q", status, VerifyOK)
	}
	if ydtwfCount.Load() != 2 {
		t.Errorf("YDtwf calls = %d, want 2", ydtwfCount.Load())
	}
	if wcuxueHits.Load() != 1 {
		t.Errorf("wcuxue calls = %d, want 1", wcuxueHits.Load())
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
			status, _, err := sess.WaitAndComplete(context.Background(), nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if status != VerifyInvalid {
				t.Errorf("status = %q, want %q", status, VerifyInvalid)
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

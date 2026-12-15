package parser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"
)

const defaultProxyTestURL = "https://accounts.google.com/robots.txt"

// ProxyTestResult describes a single proxy (or direct) connectivity probe.
type ProxyTestResult struct {
	Proxy      string `json:"proxy"`
	Masked     string `json:"masked"`
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
}

// ValidateProxyURL normalizes and validates a single proxy URL.
// Supported schemes: http, https, socks5, socks5h (with optional user:pass@).
func ValidateProxyURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("代理地址不能为空")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("代理地址格式错误: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", fmt.Errorf("不支持的代理协议 %q（仅支持 http/https/socks5/socks5h）", u.Scheme)
	}
	if u.Hostname() == "" || u.Port() == "" {
		return "", fmt.Errorf("代理地址必须包含主机和端口")
	}
	u.Scheme = scheme
	return u.String(), nil
}

// MaskProxyURL hides any password in a proxy URL so it is safe for logs and audit records.
func MaskProxyURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User == nil {
		return strings.TrimSpace(raw)
	}
	if _, hasPass := u.User.Password(); !hasPass {
		return u.String()
	}
	clone := *u
	clone.User = url.UserPassword(u.User.Username(), "***")
	return strings.ReplaceAll(clone.String(), "%2A%2A%2A", "***")
}

// NewTransport builds an *http.Transport configured for the given proxy URL.
// An empty proxyURL uses a direct connection (does not inherit host proxy env vars).
func NewTransport(proxyURL string) (*http.Transport, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.MaxIdleConns = 32
	tr.IdleConnTimeout = 90 * time.Second

	raw := strings.TrimSpace(proxyURL)
	if raw == "" {
		tr.Proxy = nil
		return tr, nil
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse proxy url: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		tr.Proxy = http.ProxyURL(u)
		return tr, nil
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if u.User != nil {
			pwd, _ := u.User.Password()
			auth = &proxy.Auth{
				User:     u.User.Username(),
				Password: pwd,
			}
		}
		baseDialer := &net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}
		dialer, err := proxy.SOCKS5("tcp", u.Host, auth, baseDialer)
		if err != nil {
			return nil, fmt.Errorf("socks5 dialer: %w", err)
		}
		tr.Proxy = nil
		if cd, ok := dialer.(proxy.ContextDialer); ok {
			tr.DialContext = cd.DialContext
		} else {
			tr.DialContext = func(_ context.Context, network, addr string) (net.Conn, error) {
				return dialer.Dial(network, addr)
			}
		}
		return tr, nil
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q", u.Scheme)
	}
}

// ProxyPicker selects proxies in round-robin order from a caller-provided slice.
type ProxyPicker struct {
	seq atomic.Uint64
}

// Pick returns "" when proxies is empty (direct connection), or the next proxy in rotation.
func (p *ProxyPicker) Pick(proxies []string) string {
	if len(proxies) == 0 {
		return ""
	}
	idx := p.seq.Add(1) - 1
	return proxies[idx%uint64(len(proxies))]
}

// TestProxy probes connectivity to Google's accounts host through proxyURL (or direct when empty).
func TestProxy(ctx context.Context, proxyURL string) ProxyTestResult {
	return testProxyTarget(ctx, proxyURL, defaultProxyTestURL)
}

func testProxyTarget(ctx context.Context, proxyURL, targetURL string) ProxyTestResult {
	raw := strings.TrimSpace(proxyURL)
	res := ProxyTestResult{
		Proxy:  raw,
		Masked: MaskProxyURL(raw),
	}
	if raw != "" {
		norm, err := ValidateProxyURL(raw)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Proxy = norm
		res.Masked = MaskProxyURL(norm)
		raw = norm
	}

	tr, err := NewTransport(raw)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("User-Agent", defaultPhoneUA)

	start := time.Now()
	resp, err := client.Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = describeProxyError(err)
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))

	res.StatusCode = resp.StatusCode
	switch {
	case resp.StatusCode == http.StatusProxyAuthRequired:
		res.Error = "代理鉴权失败 (HTTP 407)"
	case resp.StatusCode >= 200 && resp.StatusCode < 400:
		res.OK = true
	default:
		res.Error = fmt.Sprintf("目标返回异常状态码 HTTP %d", resp.StatusCode)
	}
	return res
}

func describeProxyError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "连接超时"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "连接超时"
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "proxy authentication") || strings.Contains(low, "authentication failed") || strings.Contains(low, "407"):
		return "代理鉴权失败"
	case strings.Contains(low, "connection refused") || strings.Contains(low, "actively refused"):
		return "代理拒绝连接"
	case strings.Contains(low, "no such host"):
		return "域名解析失败"
	case strings.Contains(low, "tls") || strings.Contains(low, "x509") || strings.Contains(low, "handshake"):
		return "TLS 握手失败"
	case strings.Contains(low, "eof"):
		return "连接被代理提前关闭 (EOF)"
	default:
		if len(msg) > 120 {
			return msg[:120] + "…"
		}
		return msg
	}
}

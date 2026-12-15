package parser

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"
)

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
// An empty proxyURL uses http.ProxyFromEnvironment (direct when no env proxy is set).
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
		tr.Proxy = http.ProxyFromEnvironment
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

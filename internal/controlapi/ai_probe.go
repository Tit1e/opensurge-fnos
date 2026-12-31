package controlapi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

type aiTarget struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Host  string `json:"host"`
	Path  string `json:"-"`
}

// 只允许固定的无凭据 GET。Google 后端没有公开的模型健康端点，根路径只用于判断入口可达性。
var aiTargets = []aiTarget{
	{"chatgpt", "GPT", "chatgpt.com", "/"},
	{"openai", "GPT", "api.openai.com", "/v1/models"},
	{"claude", "Claude", "claude.ai", "/"},
	{"anthropic", "Claude", "api.anthropic.com", "/v1/models"},
	{"antigravity", "Antigravity", "antigravity.google", "/"},
	{"cloudcode", "Antigravity", "cloudcode-pa.googleapis.com", "/"},
	{"daily", "Antigravity", "daily-cloudcode-pa.googleapis.com", "/"},
}

type aiSample struct {
	Manual   bool     `json:"manual,omitempty"`
	ID       string   `json:"id"`
	At       int64    `json:"at"`
	Status   string   `json:"status"`
	HTTP     int      `json:"http,omitempty"`
	Tunnel   int64    `json:"tunnel_ms,omitempty"`
	TLS      int64    `json:"tls_ms,omitempty"`
	First    int64    `json:"first_ms,omitempty"`
	Chain    []string `json:"chain,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Rule     string   `json:"rule,omitempty"`
}

func aiStatus(id string, code int, challenge bool, body string) string {
	switch {
	case challenge:
		return "challenge"
	case code == 429:
		return "limited"
	case code >= 500:
		return "server_error"
	case code == 403 || code == 451:
		if code == 451 || strings.Contains(body, "unsupported_country_region_territory") || strings.Contains(body, "not available in your country") {
			return "region"
		}
		return "forbidden"
	case code == 401 && (id == "openai" || id == "anthropic"):
		return "auth_required"
	case code == 404 && (id == "cloudcode" || id == "daily"):
		return "edge_only"
	case code >= 200 && code < 300:
		return "ok"
	case code >= 300 && code < 400:
		return "redirect"
	default:
		return "unexpected"
	}
}

// 同一域名可能有其他客户端并发访问。必须同时匹配本机探测的 TCP 源端口，不能拿策略组当前选择冒充实测出口。
func aiConnection(conns []mihomo.Connection, host, port string) *mihomo.Connection {
	for i := range conns {
		c := &conns[i]
		if c.Metadata["sourceIP"] == "127.0.0.1" && fmt.Sprint(c.Metadata["sourcePort"]) == port && sameConnectionHost(c.Metadata, host) {
			return c
		}
	}
	return nil
}

func probeAI(parent context.Context, cfg config.Config, target aiTarget) aiSample {
	return probeAIWithRoots(parent, cfg, target, nil)
}

func probeAIWithRoots(parent context.Context, cfg config.Config, target aiTarget, roots *x509.CertPool) aiSample {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	result := aiSample{ID: target.ID, At: time.Now().Unix()}
	proxy := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Mihomo.MixedPort))}
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, DisableCompression: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, MaxResponseHeaderBytes: 64 << 10}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := time.Now()
	var tlsAt time.Time
	var mu sync.Mutex
	var tunnel, handshake, first int64
	// 在发出请求时并行读取连接，避免把控制 API 延时计入首字节时间。
	observed := make(chan *mihomo.Connection, 1)
	// CONNECT 建立后立即观察，不等 TLS 成功；只短时读取同一条连接，避免漏记握手失败。
	tr.DialContext = func(dialCtx context.Context, network, addr string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(dialCtx, network, addr)
		if err != nil {
			return nil, err
		}
		_, port, _ := net.SplitHostPort(conn.LocalAddr().String())
		go func() {
			probeCtx, stop := context.WithTimeout(ctx, 600*time.Millisecond)
			defer stop()
			for _, delay := range []time.Duration{20, 65, 140, 200} {
				select {
				case <-probeCtx.Done():
					observed <- nil
					return
				case <-time.After(delay * time.Millisecond):
				}
				snapshot, err := mihomo.FetchConnections(probeCtx, cfg)
				if err != nil {
					break
				}
				if c := aiConnection(snapshot.Connections, target.Host, port); c != nil {
					observed <- c
					return
				}
			}
			observed <- nil
		}()
		return conn, nil
	}
	trace := &httptrace.ClientTrace{
		TLSHandshakeStart: func() {
			mu.Lock()
			defer mu.Unlock()
			tlsAt = time.Now()
			tunnel = max(1, tlsAt.Sub(start).Milliseconds())
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				handshake = max(1, time.Since(tlsAt).Milliseconds())
			}
		},
		GotFirstResponseByte: func() { mu.Lock(); defer mu.Unlock(); first = max(1, time.Since(start).Milliseconds()) },
	}
	req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), http.MethodGet, "https://"+target.Host+target.Path, nil)
	req.Header.Set("User-Agent", "OpenSurge/0.3 AI-Health")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	mu.Lock()
	result.Tunnel, result.TLS, result.First = tunnel, handshake, first
	mu.Unlock()
	if err != nil {
		result.Status = connectivityErrorStatus(err)
		if result.Status == "connection_error" && result.Tunnel > 0 && result.TLS == 0 {
			result.Status = "tls_error"
		}
	} else {
		defer resp.Body.Close()
		result.HTTP = resp.StatusCode
		var body []byte
		if resp.StatusCode == 403 {
			body, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
		}
		result.Status = aiStatus(target.ID, result.HTTP, resp.Header.Get("cf-mitigated") == "challenge", strings.ToLower(string(body)))
	}
	if result.Tunnel > 0 {
		if conn := <-observed; conn != nil {
			result.Rule = conn.Rule
			result.Chain = slices.Clone(conn.Chains)
			slices.Reverse(result.Chain)
		}
	}
	return result
}

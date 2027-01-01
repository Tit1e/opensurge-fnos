package route

import (
	"context"
	"io"
	"net"
	std "net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
)

// URLTest 会改写节点的全局健康和延迟历史。这里直接用指定成员拨号，
// 不接受任意 URL、请求头或重定向，不向控制面返回正文。
func probeAIEndpoint(w http.ResponseWriter, r *http.Request) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	var input struct{ Target, Name, Provider string }
	group, ok := r.Context().Value(CtxKeyProxy).(C.Proxy).Adapter().(*outboundgroup.Selector)
	if err != nil || !peer.Addr().IsLoopback() || !ok || !strings.HasPrefix(group.Name(), "智能切换 · ") || render.DecodeJSON(r.Body, &input) != nil || input.Provider == "" {
		w.WriteHeader(400)
		return
	}
	endpoint := map[string]string{"google204": "www.google.com/generate_204", "github": "api.github.com/zen", "social": "x.com/robots.txt", "gemini": "generativelanguage.googleapis.com/v1beta/models", "exit": "www.cloudflare.com/cdn-cgi/trace", "chatgpt": "chatgpt.com/", "openai": "api.openai.com/v1/models", "claude": "claude.ai/", "anthropic": "api.anthropic.com/v1/models", "antigravity": "antigravity.google/", "cloudcode": "cloudcode-pa.googleapis.com/", "daily": "daily-cloudcode-pa.googleapis.com/"}[input.Target]
	if endpoint == "" {
		w.WriteHeader(400)
		return
	}
	var selected C.Proxy
	for _, p := range group.GetProxies(false) {
		if p.Name() != input.Name {
			continue
		}
		if selected != nil || p.ProxyInfo().ProviderName != input.Provider {
			w.WriteHeader(409)
			return
		}
		selected = p
	}
	if selected == nil {
		w.WriteHeader(404)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	req, _ := std.NewRequestWithContext(ctx, "GET", "https://"+endpoint, nil)
	req.Header.Set("User-Agent", "OpenSurge/0.3 AI-Health")
	req.Header.Set("Cache-Control", "no-cache")
	tr := &std.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		meta := C.Metadata{NetWork: C.TCP}
		if err := meta.SetRemoteAddress(addr); err != nil {
			return nil, err
		}
		return selected.DialContext(ctx, &meta)
	}}
	defer tr.CloseIdleConnections()
	start := time.Now()
	resp, err := tr.RoundTrip(req)
	elapsed := time.Since(start).Milliseconds()
	if elapsed < 1 {
		elapsed = 1
	}
	if err != nil {
		render.JSON(w, r, render.M{"code": -1})
		return
	}
	defer resp.Body.Close()
	if input.Target == "exit" {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
		ip, loc := "", ""
		if err == nil && resp.StatusCode == 200 {
			for _, line := range strings.Split(string(raw), "\n") {
				k, v, _ := strings.Cut(line, "=")
				switch k {
				case "ip":
					if a, e := netip.ParseAddr(v); e == nil && a.IsGlobalUnicast() && !a.IsPrivate() {
						ip = a.String()
					}
				case "loc":
					if len(v) == 2 && v[0] >= 'A' && v[0] <= 'Z' && v[1] >= 'A' && v[1] <= 'Z' {
						loc = v
					}
				}
			}
		}
		render.JSON(w, r, render.M{"code": resp.StatusCode, "ip": ip, "country": loc})
		return
	}
	render.JSON(w, r, render.M{"code": resp.StatusCode, "ms": elapsed, "challenge": resp.Header.Get("cf-mitigated") == "challenge"})
}

func previewDomain(w http.ResponseWriter, r *http.Request) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	var in struct{ Host string }
	if err != nil || !peer.Addr().IsLoopback() || render.DecodeJSON(io.LimitReader(r.Body, 1024), &in) != nil || len(in.Host) == 0 || len(in.Host) > 253 {
		w.WriteHeader(400)
		return
	}
	render.JSON(w, r, tunnel.PreviewDomain(in.Host))
}

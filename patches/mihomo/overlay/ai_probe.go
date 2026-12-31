package route

import (
	"context"
	"net"
	std "net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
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
	endpoint := map[string]string{"chatgpt": "chatgpt.com/", "openai": "api.openai.com/v1/models", "claude": "claude.ai/", "anthropic": "api.anthropic.com/v1/models", "antigravity": "antigravity.google/", "cloudcode": "cloudcode-pa.googleapis.com/", "daily": "daily-cloudcode-pa.googleapis.com/"}[input.Target]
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
	resp, err := tr.RoundTrip(req)
	if err != nil {
		render.JSON(w, r, render.M{"code": -1})
		return
	}
	defer resp.Body.Close()
	render.JSON(w, r, render.M{"code": resp.StatusCode, "challenge": resp.Header.Get("cf-mitigated") == "challenge"})
}

package controlapi

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/lan"
)

// 仅由 NAS 入口标记当前请求，不把网段授权转换成可跨网络复用的 Cookie。
type directLANKey struct{}

func directLAN(r *http.Request) bool {
	return r.Context().Value(directLANKey{}) == true
}

type nasDirectPolicy struct {
	scope   lan.Scope
	clients netip.Prefix
	host    string
}

// 只在启动时读取本地授权，不允许网页修改网关配置时顺带扩大免密范围。
func (s *Server) loadDirectPolicy() *nasDirectPolicy {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(s.configPath), "lan-passwordless.cidr"))
	if err != nil {
		return nil
	}
	clients, err := netip.ParsePrefix(strings.TrimSpace(string(data)))
	if err != nil || !clients.Addr().Is4() || !clients.Addr().IsPrivate() || clients != clients.Masked() {
		return nil
	}
	cfg, err := config.LoadEditable(s.configPath)
	if err != nil || cfg.Gateway.Mode != config.GatewayModeSameLAN {
		return nil
	}
	scope, err := cfg.LANScope()
	if err != nil || !scope.Gateway.IsPrivate() || !scope.UsableHost(scope.Gateway) || clients.Bits() < scope.PrefixLen() || !scope.Contains(clients.Addr().AsSlice()) {
		return nil
	}
	_, port, err := net.SplitHostPort(s.addr)
	if err != nil {
		return nil
	}
	return &nasDirectPolicy{scope: scope, clients: clients, host: net.JoinHostPort(scope.Gateway.String(), port)}
}

func (p *nasDirectPolicy) allows(r *http.Request) bool {
	if p == nil || r.Host != p.host {
		return false
	}
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || local.String() != p.host {
		return false
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !p.clients.Contains(peer.Addr()) || !peer.Addr().IsPrivate() {
		return false
	}
	ip := net.IP(peer.Addr().AsSlice())
	if !p.scope.UsableHost(ip) || ip.Equal(p.scope.Gateway) {
		return false
	}
	// 转发头只能否决直连，不能作为身份依据。拒绝跨站浏览器请求。
	for h := range r.Header {
		if h == "Forwarded" || h == "Via" || h == "X-Real-Ip" || strings.HasPrefix(h, "X-Forwarded-") {
			return false
		}
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	origins := r.Header.Values("Origin")
	return len(origins) == 0 || (len(origins) == 1 && origins[0] == scheme+p.host)
}

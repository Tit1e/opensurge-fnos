package controlapi

import (
	"context"
	"encoding/json"
	"net/http"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

type periodCount struct {
	Total int `json:"total"`
	OK    int `json:"ok"`
}

func (p *periodCount) add(x aiSample) {
	p.Total++
	if goodAI(x.Status) {
		p.OK++
	}
}
func (m *aiMonitor) targets() []aiTarget { return append(slices.Clone(aiTargets), m.custom...) }

// 附加目标仅由宿主机授权，只允许无凭据的 HTTPS 根路径。它们不参与自动换路。
func (m *aiMonitor) loadExtra() {
	var extra []aiTarget
	if readJSON(filepath.Join(m.dir, "extra.json"), &extra) != nil {
		return
	}
	valid := regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,62}\.)+[a-z]{2,24}$`)
	for _, t := range extra {
		if _, ok := m.enabled[t.Group]; !ok || len(t.Host) > 253 || !valid.MatchString(t.Host) || len(m.custom) >= 6 {
			continue
		}
		t.ID = "extra-" + t.Host
		t.Path = "/"
		if !slices.Contains(m.custom, t) {
			m.custom = append(m.custom, t)
		}
	}
}
func improved(base, ms int64) bool { return base == 0 || ms > 0 && ms <= 3000 && ms*10 <= base*7 }
func testAlternative(ctx context.Context, cfg config.Config, r aiRoute, t aiTarget, node mihomo.ProxyHealth, base int64) (int64, bool) {
	var worst int64
	for i := 0; i < 2; i++ {
		v := mihomo.CheckAIProvider(ctx, cfg, r.selector, t.ID, node)
		if !goodAI(aiStatus(t.ID, v.Code, v.Challenge, "")) || !improved(base, v.MS) {
			return 0, false
		}
		worst = max(worst, v.MS)
		if base == 0 {
			break
		}
	}
	return worst, true
}
func (s *Server) handleAITools(w http.ResponseWriter, req *http.Request) {
	var input struct{ Group, ID, Probe string }
	if decodeJSON(req, &input, 2048) != nil {
		writeError(w, 400, "invalid", "Invalid request")
		return
	}
	idx := slices.IndexFunc(aiTargets, func(t aiTarget) bool { return t.Group == input.Group && t.ID == input.ID })
	if idx < 0 {
		writeError(w, 400, "invalid", "Unknown target")
		return
	}
	m := s.aiHealth
	m.mu.Lock()
	if m.busy || time.Since(m.lastManual) < 3*time.Second {
		m.mu.Unlock()
		writeError(w, 409, "busy", "busy")
		return
	}
	m.lastManual = time.Now()
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Second)
	defer cancel()
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		writeError(w, 409, "offline", "offline")
		return
	}
	groups, err := s.fetchProxyGroups(ctx, cfg)
	by := aiGroups(groups)
	r, ok := currentAI(by, input.Group)
	if err != nil || !ok {
		writeError(w, 409, "route", "Route changed")
		return
	}
	snap, err := s.fetchProxyHealth(ctx, cfg)
	if err != nil {
		writeError(w, 409, "offline", "offline")
		return
	}
	target := input.ID
	id := input.Probe
	if id == "exit" {
		target = "exit"
		id = r.probeID
	}
	for _, n := range snap.Proxies {
		if id == "" || n.ProbeID != id || memberID(by[r.selector], n.Name) != id || memberID(by[r.region], n.Name) != id || target != "exit" && id == r.probeID {
			continue
		}
		v := mihomo.CheckAIProvider(ctx, cfg, r.selector, target, n)
		if !s.sameAIRoute(ctx, cfg, r, n) {
			writeError(w, 409, "route", "Route changed")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, map[string]any{"node": n.Name, "provider": n.Provider, "result": v})
		return
	}
	writeError(w, 409, "node", "Node unavailable")
}
func (s *Server) handleAIPolicy(w http.ResponseWriter, r *http.Request) {
	var policy qualityPolicy
	if decodeJSON(r, &policy, 2048) != nil || policy.MaxRate < 0 || policy.MaxRate > 100 || len(policy.Prefer) > 96 {
		writeError(w, 400, "invalid", "Invalid policy")
		return
	}
	m := s.aiHealth
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		writeError(w, 409, "busy", "busy")
		return
	}
	raw, _ := json.Marshal(policy)
	if writeAtomic(filepath.Join(m.dir, "quality-policy.json"), raw, 0600) != nil {
		writeError(w, 500, "save_failed", "Cannot save")
		return
	}
	m.quality.Policy = policy
	m.insights.wins = nil
	writeJSON(w, 200, policy)
}

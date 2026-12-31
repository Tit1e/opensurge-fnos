package controlapi

import (
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
	"open-mihomo-gateway/internal/runtime"
)

var dashboardDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

type pathEvidence struct {
	Chain    []string `json:"chain"`
	Rule     string   `json:"rule,omitempty"`
	Payload  string   `json:"payload,omitempty"`
	Start    string   `json:"start,omitempty"`
	Provider string   `json:"provider,omitempty"`
	Delay    int      `json:"delay,omitempty"`
	Score    *int     `json:"score,omitempty"`
}

// 同名跨订阅节点仅凭连接链无法归属，不使用当前选项倒推历史出口。
func (m *aiMonitor) describePath(chain []string, id string, health []mihomo.ProxyHealth) pathEvidence {
	out := pathEvidence{Chain: chain}
	if len(chain) == 0 {
		return out
	}
	var node *mihomo.ProxyHealth
	for i := range health {
		n := &health[i]
		if n.Name != chain[len(chain)-1] || id != "" && n.ProbeID != id {
			continue
		}
		if node != nil {
			return out
		}
		node = n
	}
	if node == nil {
		return out
	}
	out.Provider = node.Provider
	out.Delay = node.DelayMS
	if node.ProbeID != "" {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, name := range chain {
			rank := m.quality.lookup(name, node.ProbeID)
			if rank.ID != "" {
				out.Score = &rank.Score
				break
			}
		}
	}
	return out
}

func selectedChain(name string, groups []mihomo.ProxyGroup) ([]string, string) {
	by := aiGroups(groups)
	chain := []string{name}
	id := ""
	for {
		g, ok := by[name]
		if !ok || id != "" {
			return chain, id
		}
		if g.Selected == "" || slices.Contains(chain, g.Selected) || strings.EqualFold(g.Type, "LoadBalance") {
			return chain, ""
		}
		name = g.Selected
		chain = append(chain, name)
		id = g.SelectedProbeID
	}
}

func (s *Server) handleRouteLookup(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Host string `json:"host"`
	}
	if decodeJSON(r, &input, 1024) != nil {
		writeError(w, 400, "domain", "Invalid domain")
		return
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(input.Host), "."))
	if len(host) > 253 || !dashboardDomain.MatchString(host) {
		writeError(w, 422, "domain", "Invalid domain")
		return
	}
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		writeError(w, 503, "offline", "Unavailable")
		return
	}
	ctx := r.Context()
	preview, pe := mihomo.PreviewDomain(ctx, cfg, host)
	live, le := s.fetchConnections(ctx, cfg)
	if pe != nil && le != nil {
		writeError(w, 503, "offline", "Unavailable")
		return
	}
	health, _ := s.fetchProxyHealth(ctx, cfg)
	var predicted *pathEvidence
	if pe == nil && preview != nil && preview.Policy != "" {
		groups, _ := s.fetchProxyGroups(ctx, cfg)
		chain, id := selectedChain(preview.Policy, groups)
		x := s.aiHealth.describePath(chain, id, health.Proxies)
		predicted = &x
	}
	observed := []pathEvidence{}
	count := 0
	if le == nil {
		for _, c := range live.Connections {
			if !sameConnectionHost(c.Metadata, host) {
				continue
			}
			count++
			if len(observed) >= 8 {
				continue
			}
			chain := slices.Clone(c.Chains)
			slices.Reverse(chain)
			x := s.aiHealth.describePath(chain, "", health.Proxies)
			x.Rule = c.Rule
			x.Payload = c.RulePayload
			x.Start = c.Start
			observed = append(observed, x)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"schema_version": SchemaVersion, "host": host, "at": time.Now().Unix(), "preview": preview, "predicted": predicted, "observed": observed, "count": count, "live_available": le == nil})
}

func cgroupCounter(path, key string) *uint64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if key != "" {
			if len(fields) != 2 || fields[0] != key {
				continue
			}
			fields = fields[1:]
		}
		if len(fields) == 1 {
			if v, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
				return &v
			}
		}
	}
	return nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		writeError(w, 503, "offline", "Unavailable")
		return
	}
	result := map[string]any{"schema_version": SchemaVersion, "at": time.Now().UnixMilli(), "cpu_us": cgroupCounter("/sys/fs/cgroup/cpu.stat", "usage_usec"), "memory": cgroupCounter("/sys/fs/cgroup/memory.current", "")}
	if state, exists, err := runtime.LoadState(runtime.NewPaths(cfg).StateFile); err == nil && exists && !state.StartedAt.IsZero() {
		result["started"] = state.StartedAt.Unix()
	}
	ad := mihomo.ReadAdStats(r.Context(), cfg)
	if a, _, err := s.loadAds(); err == nil && ad != nil {
		ad.Disabled = ad.Disabled || !a.Enabled || a.Pause > time.Now().Unix()
	}
	result["ad"] = ad
	// 规则计数随内核重启归零，今日拦截与广告中心共用 NAS 本地日期。
	var history struct {
		Days map[string]int `json:"days"`
	}
	if readJSON(s.adPath("ad-history.json"), &history) == nil && history.Days != nil {
		result["blocked_today"] = history.Days[time.Now().Format("2006-01-02")]
	}
	writeJSON(w, 200, result)
}

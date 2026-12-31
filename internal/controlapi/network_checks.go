package controlapi

import (
	"context"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/gateway"
	"open-mihomo-gateway/internal/mihomo"
)

func (s *Server) networkChecks(ctx context.Context) []checkItem {
	now := time.Now().Unix()
	rows := []checkItem{{ID: "gateway", At: now, State: "unknown"}}
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		rows[0].State = "invalid_config"
		return rows
	}
	st, err := s.gatewayStatus(ctx, cfg)
	if err != nil {
		return rows
	}
	if st.StopRequested || st.RuntimeState != "active" {
		rows[0].State = "inactive"
		return rows
	}
	if !strings.HasPrefix(st.Mihomo, "running") || st.MihomoError != "" {
		rows[0].State = "core"
		return rows
	}
	rows[0].State = "ok"
	local := checkItem{ID: "lan", At: now, State: "ok"}
	if cfg.Transparent.TUNEnabled() && st.TUN != "ready" {
		local.State = "tun_missing"
	} else if fault, err := gateway.LocalNetworkFault(ctx, cfg, st); err != nil {
		local.State = "unknown"
	} else if fault != "" {
		local.State = fault
	}
	forward := checkItem{ID: "ipv4", At: now, State: "unknown"}
	switch st.Forwarding {
	case "enabled":
		forward.State = "ok"
	case "disabled":
		forward.State = "off"
	}
	rows = append(rows, local, forward)
	data, _ := os.ReadFile(cfg.Mihomo.Config)
	snap, err := mihomo.FetchProviders(ctx, cfg)
	if err == nil {
		ad := ruleCheck(data, snap, now)
		if a, _, e := s.loadAds(); e == nil && (!a.Enabled || a.Pause > now) {
			ad.State = "disabled"
		}
		rows = append(rows, ad)
		fresh := providerFreshness(data, snap, time.Now())
		for _, key := range []string{"stash", "qsm"} {
			x := checkItem{ID: "provider." + key, State: "unknown", At: now}
			if stale, ok := fresh[key]; ok {
				x.State = "ok"
				if stale {
					x.State = "stale"
				}
			}
			rows = append(rows, x)
		}
	} else {
		rows = append(rows, checkItem{ID: "providers", State: "unavailable", At: now})
	}
	targets, _ := selectedConnectivityTargets([]string{"baidu", "bilibili", "google", "github"})
	sites := make([]checkItem, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, _ := url.Parse(t.URL)
			v := probeAI(ctx, cfg, aiTarget{ID: t.ID, Host: u.Hostname(), Path: u.RequestURI()})
			sites[i] = siteCheck(t, v)
		}()
	}
	wg.Wait()
	rows = append(rows, sites...)
	return append(rows, s.aiChecks(ctx, cfg)...)
}

func ruleCheck(data []byte, snap mihomo.ProvidersSnapshot, now int64) checkItem {
	x := checkItem{ID: "adblock", At: now, State: "unknown"}
	var doc struct {
		Rules []string `yaml:"rules"`
	}
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Rules) == 0 {
		return x
	}
	x.State = "missing"
	for _, p := range snap.RuleProviders {
		if p.Name == "global-adblock" {
			x.Count = p.RuleCount
		}
	}
	for _, line := range doc.Rules {
		parts := strings.Split(line, ",")
		if len(parts) >= 3 && strings.TrimSpace(parts[0]) == "RULE-SET" && strings.TrimSpace(parts[1]) == "global-adblock" && strings.TrimSpace(parts[2]) == "REJECT" && x.Count > 0 {
			x.State = "ok"
			break
		}
	}
	return x
}
func siteCheck(t ConnectivityTarget, v aiSample) checkItem {
	x := checkItem{ID: t.ID, At: v.At, Code: v.HTTP, MS: v.First, Route: connectivityRoute(v.Chain), State: v.Status}
	switch {
	case x.Route != "unknown" && x.Route != t.ExpectedRoute:
		x.State = "mismatch"
	case v.HTTP > 0 && (v.HTTP < 200 || v.HTTP >= 400 || t.ID == "google" && v.HTTP != 204):
		x.State = "http_error"
	case v.HTTP > 0 && x.Route == "unknown":
		x.State = "unconfirmed"
	case v.HTTP > 0:
		x.State = "ok"
	}
	return x
}

func (s *Server) aiChecks(ctx context.Context, cfg config.Config) []checkItem {
	m := s.aiHealth
	now := time.Now().Unix()
	latest := map[string]aiSample{}
	m.mu.Lock()
	for _, x := range m.history {
		if !x.Manual && x.At >= now-180 && x.At <= now && x.At > latest[x.ID].At {
			latest[x.ID] = x
		}
	}
	m.mu.Unlock()
	var rows []checkItem
	tested := false
	for _, t := range aiTargets {
		v, ok := latest[t.ID]
		x := checkItem{ID: "ai." + t.ID, State: "unknown", At: now}
		if ok {
			x.At = v.At
			x.Code = v.HTTP
			x.MS = v.First
			x.State = "response"
			if goodAI(v.Status) {
				x.State = "ok"
			} else if hardFailure(v.Status) {
				x.State = "ai_error"
			} else if v.Status == "challenge" {
				x.State = "challenge"
			}
		}
		rows = append(rows, x)
		if !tested && x.State == "ai_error" && len(v.Chain) >= 3 {
			tested = true
			if alt, ok := s.compareAI(ctx, cfg, t, v); ok {
				rows = append(rows, alt)
			}
		}
	}
	return rows
}

// 仅对近期明确命中当前智能组和出口的故障，独立探测一个同地区候选，不写测速或切换记录。
func (s *Server) compareAI(ctx context.Context, cfg config.Config, t aiTarget, v aiSample) (checkItem, bool) {
	var x checkItem
	groups, err := s.fetchProxyGroups(ctx, cfg)
	if err != nil {
		return x, false
	}
	by := aiGroups(groups)
	r, ok := currentAI(by, t.Group)
	if !ok || !slices.Contains(v.Chain, r.service) || !slices.Contains(v.Chain, r.selector) || v.Chain[len(v.Chain)-1] != r.leaf {
		return x, false
	}
	snap, err := s.fetchProxyHealth(ctx, cfg)
	if err != nil {
		return x, false
	}
	m := s.aiHealth
	m.mu.Lock()
	nodes := m.rankedCandidates(r, by, snap.Proxies)
	m.mu.Unlock()
	if len(nodes) == 0 {
		return x, false
	}
	a := mihomo.CheckAIProvider(ctx, cfg, r.selector, t.ID, nodes[0])
	if !s.sameAIRoute(ctx, cfg, r, nodes[0]) {
		return x, false
	}
	x = checkItem{ID: "backup." + t.ID, At: time.Now().Unix(), State: "unknown", MS: a.MS, Code: max(0, a.Code)}
	if goodAI(aiStatus(t.ID, a.Code, a.Challenge, "")) {
		x.State = "alternative"
	}
	return x, true
}

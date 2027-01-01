package controlapi

import (
	"context"
	"slices"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

// 地区 URLTest 只负责冷启动或订阅删除旧节点后的引导。仅接管已由实际请求验证的同一出口，
// 不对共享组写入，不把固定到原出口当成故障切换消耗冷却额度。
func (s *Server) stabilizeAI(ctx context.Context, cfg config.Config, by map[string]mihomo.ProxyGroup, nodes []mihomo.ProxyHealth, rows []aiSample) bool {
	m := s.aiHealth
	if m.fail.blocked {
		return false
	}
	changed := false
	for _, t := range aiTargets {
		if t.ID != "openai" && t.ID != "anthropic" && t.ID != "cloudcode" {
			continue
		}
		r, ok := currentAI(by, t.Group)
		if !ok || !m.enabled[t.Group] || r.selection != r.region || ctx.Err() != nil {
			continue
		}
		now := time.Now()
		if now.Before(m.retryStable[t.Group]) {
			continue
		}
		idx := slices.IndexFunc(nodes, func(n mihomo.ProxyHealth) bool { return n.Name == r.leaf && n.ProbeID == r.probeID && n.Provider != "" })
		if idx < 0 {
			continue
		}
		n := nodes[idx]
		tested, err := time.Parse(time.RFC3339Nano, n.TestedAt)
		if err != nil || now.Sub(tested) > 180*time.Second || tested.After(now.Add(5*time.Second)) || n.Status != "reachable" || n.DelayMS <= 0 || m.quality.lookup(t.Group, n.ProbeID).Until != 0 {
			continue
		}
		if !slices.ContainsFunc(rows, func(x aiSample) bool {
			return !x.Manual && x.ID == t.ID && x.At <= now.Unix() && now.Unix()-x.At <= 60 && x.Provider == n.Provider && goodAI(x.Status) && x.First > 0 && x.First <= 3000 && len(x.Chain) >= 4 && x.Chain[len(x.Chain)-1] == r.leaf && slices.Contains(x.Chain, r.selector) && slices.Contains(x.Chain, r.region) && slices.Contains(x.Chain, t.Group)
		}) {
			continue
		}
		if !s.sameAIRoute(ctx, cfg, r, n) {
			continue
		}
		state, _ := s.commitAI(ctx, cfg, r, t, n, 0)
		changed = true
		if state != "switched" {
			m.retryStable[t.Group] = now.Add(5 * time.Minute)
			continue
		}
		delete(m.retryStable, t.Group)
	}
	return changed
}

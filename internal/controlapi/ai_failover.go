package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

type aiSwitch struct {
	After     int64  `json:"after_ms,omitempty"`
	At        int64  `json:"at"`
	Service   string `json:"service"`
	Target    string `json:"target"`
	Region    string `json:"region"`
	From      string `json:"from"`
	To        string `json:"to,omitempty"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
	Baseline  int64  `json:"baseline,omitempty"`
	Candidate int64  `json:"candidate_ms,omitempty"`
	Score     int    `json:"score,omitempty"`
}
type aiStreak struct {
	slow  bool
	first [3]int64
	route aiRoute
	at    int64
	n     int
}
type aiFailover struct {
	Events  []aiSwitch `json:"events"`
	streak  map[string]aiStreak
	blocked bool
}

func (m *aiMonitor) loadFailover() {
	m.fail.streak = make(map[string]aiStreak)
	raw, err := os.ReadFile(filepath.Join(m.dir, "switches.json"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || json.Unmarshal(raw, &m.fail) != nil {
		m.fail.blocked = true
		m.warning = "switches"
	}
}

func (f *aiFailover) reset(service string) {
	for _, t := range aiTargets {
		if t.Group == service {
			delete(f.streak, t.ID)
		}
	}
}

func (m *aiMonitor) saveSwitch(event aiSwitch, update bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if update {
		m.fail.Events[0] = event
	} else {
		m.fail.Events = append([]aiSwitch{event}, m.fail.Events...)
	}
	// 不允许大量无候选事件挤掉其他服务的冷却记录。
	m.fail.Events = slices.DeleteFunc(m.fail.Events, func(x aiSwitch) bool { return event.At-x.At >= 86400 })
	raw, _ := json.Marshal(m.fail)
	if writeAtomic(filepath.Join(m.dir, "switches.json"), raw, 0600) != nil {
		m.fail.blocked = true
		m.warning = "switches"
		return false
	}
	return true
}

type aiRoute struct{ service, region, selector, selection, leaf, probeID string }

func aiGroups(groups []mihomo.ProxyGroup) map[string]mihomo.ProxyGroup {
	by := map[string]mihomo.ProxyGroup{}
	for _, g := range groups {
		by[g.Name] = g
	}
	return by
}

func memberID(g mihomo.ProxyGroup, name string) string {
	i := slices.Index(g.Options, name)
	if i < 0 || len(g.Options) != len(g.OptionProbeIDs) || slices.Contains(g.Options[i+1:], name) {
		return ""
	}
	return g.OptionProbeIDs[i]
}

func currentAI(by map[string]mihomo.ProxyGroup, service string) (aiRoute, bool) {
	parent := by[service]
	regions := mihomo.AIRegions
	if slices.Contains(mihomo.SmartServices, service) {
		regions = mihomo.SmartRegions
	}
	for _, region := range regions {
		selector := mihomo.AISelector(service, region)
		if parent.Selected != selector || parent.Type != "Selector" {
			continue
		}
		child, base := by[selector], by[region]
		if child.Type != "Selector" || base.Type != "URLTest" || len(child.Options) == 0 || child.Options[0] != region {
			return aiRoute{}, false
		}
		leaf, id := child.Selected, child.SelectedProbeID
		if leaf == region {
			leaf, id = base.Selected, base.SelectedProbeID
		}
		if id == "" || memberID(child, leaf) != id || memberID(base, leaf) != id {
			return aiRoute{}, false
		}
		return aiRoute{service, region, selector, child.Selected, leaf, id}, true
	}
	return aiRoute{}, false
}

func (r aiRoute) candidates(by map[string]mihomo.ProxyGroup, health []mihomo.ProxyHealth) []mihomo.ProxyHealth {
	var out []mihomo.ProxyHealth
	for _, p := range health {
		if p.Name == r.leaf || p.Provider == "" || p.ProbeID == "" || p.Status != "reachable" || p.DelayMS <= 0 || memberID(by[r.region], p.Name) != p.ProbeID || memberID(by[r.selector], p.Name) != p.ProbeID {
			continue
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DelayMS < out[j].DelayMS })
	return out
}

func (f *aiFailover) ready(r aiRoute, t aiTarget, x aiSample) bool {
	// 必须有同一个策略和出口的连续定时样本。没有捕获到连接时不猜测归属。
	bad := hardFailure(x.Status)
	slow := goodAI(x.Status) && x.First > 3000
	if (!bad && !slow) || len(x.Chain) < 3 || !slices.Contains(x.Chain, r.service) || !slices.Contains(x.Chain, r.selector) || x.Chain[len(x.Chain)-1] != r.leaf {
		delete(f.streak, t.ID)
		return false
	}
	a := f.streak[t.ID]
	if a.slow != slow || a.route != r || x.At-a.at > 100 || x.At <= a.at {
		a = aiStreak{route: r, slow: slow}
	}
	a.first[a.n%3] = x.First
	a.n++
	a.at = x.At
	f.streak[t.ID] = a
	if a.n < 3 || f.blocked {
		return false
	}
	return f.available(r, x.At)
}
func (f *aiFailover) available(r aiRoute, at int64) bool {
	if f.blocked {
		return false
	}
	switches := 0
	for _, e := range f.Events {
		if e.Service != r.service {
			continue
		}
		age := at - e.At
		if e.To == "" {
			if age < 300 {
				return false
			}
			continue
		}
		if age < 1800 {
			return false
		}
		if age < 3600 {
			switches++
		}
	}
	return switches < 2
}

func goodAI(state string) bool {
	return state == "ok" || state == "auth_required" || state == "edge_only"
}

// 只有后台周期触发。手动检查、查看记录、改开关不执行切换。
func (s *Server) failoverAI(parent context.Context, cfg config.Config, rows []aiSample, health []mihomo.ProxyHealth) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	groups, err := s.fetchProxyGroups(ctx, cfg)
	if err != nil {
		return
	}
	by := aiGroups(groups)
	m := s.aiHealth
	defer func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.progress = map[string]int{}
		for id, item := range m.fail.streak {
			if time.Now().Unix()-item.at <= 100 {
				m.progress[id] = min(3, item.n)
			}
		}
	}()
	for _, t := range aiTargets {
		r, ok := currentAI(by, t.Group)
		if !ok {
			m.fail.reset(t.Group)
			continue
		}
		i := slices.IndexFunc(rows, func(x aiSample) bool { return x.ID == t.ID })
		if i < 0 {
			continue
		}
		sample := rows[i]
		// 上游在握手前断开时 /connections 可能抓不到连接。只接受最近一次确实走过
		// 同一子组的记录，且必须再次通过内核对当前成员做单独的失败复核。
		missing := len(sample.Chain) == 0
		if missing {
			for j := len(m.history) - 1; j >= 0; j-- {
				prev := m.history[j]
				if sample.At-prev.At > 600 {
					break
				}
				if prev.ID == t.ID && len(prev.Chain) > 0 {
					sample.Chain = prev.Chain
					break
				}
			}
		}
		if missing && goodAI(sample.Status) {
			delete(m.fail.streak, t.ID)
			continue
		}
		if !m.fail.ready(r, t, sample) {
			continue
		}
		if missing {
			idx := slices.IndexFunc(health, func(p mihomo.ProxyHealth) bool { return p.ProbeID == r.probeID && p.Name == r.leaf })
			if idx < 0 {
				return
			}
			code, _ := mihomo.ProbeAIProvider(ctx, cfg, r.selector, t.ID, health[idx])
			if code != -1 {
				m.fail.reset(t.Group)
				return
			}
		}
		event := aiSwitch{Reason: sample.Status, At: time.Now().Unix(), Service: t.Group, Target: t.ID, Region: r.region, From: r.leaf, State: "no_candidate"}
		streak := m.fail.streak[t.ID]
		if streak.slow {
			event.Reason = "slow"
			event.Baseline = min(streak.first[0], streak.first[1], streak.first[2])
		}
		for _, candidate := range m.rankedCandidates(r, by, health) {
			ms, ok := testAlternative(ctx, cfg, r, t, candidate, event.Baseline)
			if !ok {
				continue
			}
			// 用户改选、订阅刷新或地区自动组换了出口时，放弃过时的决策。
			if !s.sameAIRoute(ctx, cfg, r, candidate) {
				return
			}
			event.To = candidate.Name
			event.Candidate = ms
			event.Score = m.quality.lookup(r.service, candidate.ProbeID).Score
			event.State = "pending"
			if !m.saveSwitch(event, false) {
				return
			}
			event.State, event.After = s.commitAI(ctx, cfg, r, t, candidate, event.Baseline)
			m.saveSwitch(event, true)
			s.bark.aiResult(event)
			m.fail.reset(t.Group)
			return
		}
		if ctx.Err() == nil {
			m.saveSwitch(event, false)
			s.bark.aiResult(event)
		}
		m.fail.reset(t.Group)
		return
	}
	if !s.stabilizeAI(ctx, cfg, by, health, rows) {
		s.optimizeAI(ctx, cfg, by, health, rows)
	}
}

func (s *Server) sameAIRoute(ctx context.Context, cfg config.Config, want aiRoute, node mihomo.ProxyHealth) bool {
	groups, err := s.fetchProxyGroups(ctx, cfg)
	if err != nil {
		return false
	}
	by := aiGroups(groups)
	actual, ok := currentAI(by, want.service)
	return ok && actual == want && memberID(by[want.selector], node.Name) == node.ProbeID && memberID(by[want.region], node.Name) == node.ProbeID
}

func (s *Server) commitAI(ctx context.Context, cfg config.Config, r aiRoute, t aiTarget, node mihomo.ProxyHealth, baseline int64) (string, int64) {
	// 只写独立子组。即使请求超时，也先回读确认，绝不重发或覆盖用户的顶层选择。
	if ctx.Err() != nil || !s.sameAIRoute(ctx, cfg, r, node) {
		return "unconfirmed", 0
	}
	_ = mihomo.SelectProxyGroup(ctx, cfg, r.selector, node.Name)
	after := r
	after.leaf, after.selection, after.probeID = node.Name, node.Name, node.ProbeID
	confirm, stop := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer stop()
	if !s.sameAIRoute(confirm, cfg, after, node) {
		return "unconfirmed", 0
	}
	sample := s.aiHealth.probe(confirm, cfg, t)
	if sample.At > 0 {
		if len(sample.Chain) > 0 && sample.Chain[len(sample.Chain)-1] == node.Name {
			sample.Provider = node.Provider
		}
		s.aiHealth.mu.Lock()
		s.aiHealth.record([]aiSample{sample}, time.Now().Unix())
		s.aiHealth.mu.Unlock()
	}
	if improved(baseline, sample.First) && goodAI(sample.Status) && len(sample.Chain) > 0 && sample.Chain[len(sample.Chain)-1] == node.Name && slices.Contains(sample.Chain, r.selector) {
		return "switched", sample.First
	}
	if !s.sameAIRoute(confirm, cfg, after, node) {
		return "unconfirmed", 0
	}
	if err := mihomo.SelectProxyGroup(confirm, cfg, r.selector, r.selection); err != nil {
		return "unconfirmed", 0
	}
	groups, err := s.fetchProxyGroups(confirm, cfg)
	if err == nil && aiGroups(groups)[r.selector].Selected == r.selection {
		return "rolled_back", 0
	}
	return "unconfirmed", 0
}

// 页面只展示当前策略确实支持的选项，未能读取内核时不猜测开关状态。
type aiMode struct {
	Stable   bool     `json:"stable"`
	Leaf     string   `json:"leaf,omitempty"`
	Selected string   `json:"selected"`
	Current  string   `json:"current"`
	Members  []string `json:"members"`
	Options  []string `json:"options"`
	Region   string   `json:"region,omitempty"`
	Active   bool     `json:"active"`
}

func (s *Server) aiModes(ctx context.Context) map[string]aiMode {
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		return nil
	}
	groups, err := s.fetchProxyGroups(ctx, cfg)
	if err != nil {
		return nil
	}
	by := aiGroups(groups)
	out := map[string]aiMode{}
	for _, name := range []string{"GPT", "Claude", "Antigravity"} {
		parent, ok := by[name]
		if !ok {
			continue
		}
		mode := aiMode{Selected: parent.Selected}
		route, active := currentAI(by, name)
		mode.Active = active
		if active {
			mode.Stable = route.selection != route.region
			mode.Leaf = route.leaf
			mode.Current = route.probeID
			mode.Members = by[route.selector].OptionProbeIDs
		}
		for _, region := range mihomo.AIRegions {
			option := mihomo.AISelector(name, region)
			if slices.Contains(parent.Options, option) && slices.Contains(parent.Options, region) {
				mode.Options = append(mode.Options, option)
				if parent.Selected == option {
					mode.Region = region
				}
			}
		}
		out[name] = mode
	}
	return out
}

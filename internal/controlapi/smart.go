package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

// 模板只引用内核白名单内的无凭据探测目标。响应策略按目标区分，拒绝和限流不视为网络故障。
var smartTargets = map[string][]string{"选择代理": {"google204", "github"}, "常用代理": {"github", "social", "google204"}, "AI": {"gemini"}, mihomo.MediaGroup: {"youtube", "spotify", "disney"}, "Netflix": {"netflix"}}

type smartConfig struct {
	Mode     string `json:"mode"`
	Region   string `json:"region"`
	Previous string `json:"previous,omitempty"`
	Optimize bool   `json:"optimize"`
}
type smartReport struct {
	Decisions []selectionDecision    `json:"decisions,omitempty"`
	Fallback  string                 `json:"fallback,omitempty"`
	Media     map[string]mediaSample `json:"media,omitempty"`
	Current   string                 `json:"current,omitempty"`
	smartConfig
	Service  string     `json:"service"`
	Selected string     `json:"selected"`
	Leaf     string     `json:"leaf"`
	Regions  []string   `json:"regions"`
	State    string     `json:"state"`
	At       int64      `json:"at"`
	MS       int64      `json:"ms"`
	Target   string     `json:"target"`
	Pending  int        `json:"pending"`
	Days     []aiDay    `json:"days"`
	Events   []aiSwitch `json:"events"`
}
type smartStore struct {
	Tested map[string]int64
	Speed  map[string]mediaSample
	Config map[string]smartConfig
	Days   []aiDay
	Events []aiSwitch
}
type smartCenter struct {
	mu         sync.Mutex
	work       sync.Mutex
	path       string
	data       smartStore
	invalid    bool
	latest     map[string]smartReport
	trend      aiInsights
	fail       aiFailover
	quarantine map[string]int64
	tick       int
}

func newSmartCenter(dir string) *smartCenter {
	c := &smartCenter{path: filepath.Join(dir, "smart-center.json"), latest: map[string]smartReport{}, quarantine: map[string]int64{}}
	err := readJSON(c.path, &c.data)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		c.invalid = true
	}
	if c.data.Config == nil {
		c.data.Config = map[string]smartConfig{}
	}
	if c.data.Tested == nil {
		c.data.Tested = map[string]int64{}
	}
	if c.data.Speed == nil {
		c.data.Speed = map[string]mediaSample{}
	}
	for name, p := range c.data.Config {
		if !slices.Contains(mihomo.SmartServices, name) || !slices.Contains([]string{"manual", "managed", "monitor"}, p.Mode) || p.Mode == "managed" && !slices.Contains(mihomo.SmartRegions, p.Region) {
			c.invalid = true
		}
	}
	c.fail.streak = map[string]aiStreak{}
	c.fail.Events = c.data.Events
	c.trend.Days = c.data.Days
	c.trend.last = map[string]int64{}
	return c
}
func (c *smartCenter) save() bool {
	if c.invalid {
		return false
	}
	c.data.Days = c.trend.Days
	c.data.Events = c.fail.Events
	raw, err := json.Marshal(c.data)
	if err != nil || writeAtomic(c.path, raw, 0600) != nil {
		c.invalid = true
		return false
	}
	return true
}
func smartRegions(by map[string]mihomo.ProxyGroup, name string) []string {
	p := by[name]
	var out []string
	if p.Type != "Selector" {
		return out
	}
	for _, region := range mihomo.SmartRegions {
		key := mihomo.AISelector(name, region)
		ch := by[key]
		if slices.Contains(p.Options, region) && slices.Contains(p.Options, key) && ch.Type == "Selector" && len(ch.Options) > 1 && ch.Options[0] == region && by[region].Type == "URLTest" {
			out = append(out, region)
		}
	}
	return out
}
func (c *smartCenter) setting(name string) smartConfig {
	if v, ok := c.data.Config[name]; ok {
		return v
	}
	return smartConfig{Mode: "monitor"}
}

// 仅监控时沿用户当前选择解析真实节点，写操作只允许作用于明确托管的独立子组。
func smartRoute(by map[string]mihomo.ProxyGroup, name string, p smartConfig) (aiRoute, bool) {
	if p.Mode == "managed" {
		r, ok := currentAI(by, name)
		return r, ok && r.region == p.Region && slices.Contains(smartRegions(by, name), r.region)
	}
	region := by[name].Selected
	if !slices.Contains(smartRegions(by, name), region) {
		return aiRoute{}, false
	}
	g := by[region]
	sel := mihomo.AISelector(name, region)
	if g.SelectedProbeID == "" || memberID(g, g.Selected) != g.SelectedProbeID || memberID(by[sel], g.Selected) != g.SelectedProbeID {
		return aiRoute{}, false
	}
	return aiRoute{name, region, sel, region, g.Selected, g.SelectedProbeID}, true
}
func (s *Server) handleSmart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c := s.smart
	if r.Method == http.MethodPut {
		if !c.work.TryLock() {
			writeError(w, 409, "busy", "busy")
			return
		}
		defer c.work.Unlock()
	}
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		writeError(w, 409, "offline", "offline")
		return
	}
	groups, err := s.fetchProxyGroups(r.Context(), cfg)
	if err != nil {
		writeError(w, 409, "offline", "offline")
		return
	}
	by := aiGroups(groups)
	if r.Method == http.MethodPut {
		var v struct {
			Service, Mode, Region, Expected string
			Optimize                        bool
		}
		if decodeJSON(r, &v, 2048) != nil || !slices.Contains(mihomo.SmartServices, v.Service) || !slices.Contains([]string{"manual", "monitor", "managed"}, v.Mode) {
			writeError(w, 400, "invalid", "invalid")
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		old := c.setting(v.Service)
		next := smartConfig{Mode: v.Mode, Optimize: v.Optimize}
		parent := by[v.Service]
		want := parent.Selected
		if c.invalid || parent.Type != "Selector" || parent.Selected != v.Expected {
			writeError(w, 409, "changed", "changed")
			return
		}
		if v.Mode == "managed" {
			if !slices.Contains(smartRegions(by, v.Service), v.Region) {
				writeError(w, 409, "region", "region")
				return
			}
			next.Region = v.Region
			next.Previous = parent.Selected
			if mihomo.IsSmartSelector(parent.Selected) {
				next.Previous = old.Previous
				if next.Previous == "" {
					next.Previous = v.Region
				}
			}
			want = mihomo.AISelector(v.Service, v.Region)
		} else if mihomo.IsSmartSelector(parent.Selected) {
			want = old.Previous
			if !slices.Contains(parent.Options, want) || mihomo.IsSmartSelector(want) {
				writeError(w, 409, "changed", "changed")
				return
			}
		}
		if want != parent.Selected {
			if mihomo.SelectProxyGroup(r.Context(), cfg, v.Service, want) != nil {
				writeError(w, 409, "failed", "failed")
				return
			}
			gs, e := s.fetchProxyGroups(r.Context(), cfg)
			if e != nil || aiGroups(gs)[v.Service].Selected != want {
				writeError(w, 409, "changed", "changed")
				return
			}
		}
		c.data.Config[v.Service] = next
		if !c.save() {
			c.data.Config[v.Service] = old
			if want != parent.Selected {
				if gs, e := s.fetchProxyGroups(r.Context(), cfg); e == nil && aiGroups(gs)[v.Service].Selected == want {
					_ = mihomo.SelectProxyGroup(r.Context(), cfg, v.Service, parent.Selected)
				}
			}
			writeError(w, 500, "storage", "storage")
			return
		}
		delete(c.latest, v.Service)
		delete(c.fail.streak, v.Service)
		delete(c.trend.last, v.Service)
		for k := range c.trend.wins {
			if k.route.service == v.Service {
				delete(c.trend.wins, k)
			}
		}
		writeJSON(w, 200, next)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	reports := []smartReport{}
	history := c.trend.summary(time.Now())
	for _, name := range mihomo.SmartServices {
		v := c.latest[name]
		v.Service = name
		v.Decisions = s.decisions.history(name)
		v.smartConfig = c.setting(name)
		v.Selected = by[name].Selected
		v.Regions = smartRegions(by, name)
		v.Days = history[name]
		route, ok := smartRoute(by, name, v.smartConfig)
		if ok {
			v.Leaf = route.leaf
			v.Current = route.probeID
			v.Media = s.reportMedia(name, route, time.Now())
			if v.Mode != "managed" {
				v.Region = route.region
			}
		}
		if !ok {
			v.State = "paused"
		}
		if v.At != 0 && time.Now().Unix()-v.At > 150 {
			v.State = "unknown"
			v.MS = 0
		}
		if v.Mode == "manual" {
			v.State = "manual"
		}
		for _, e := range c.data.Events {
			if e.Service == name && time.Now().Unix()-e.At < 86400 {
				v.Events = append(v.Events, e)
			}
		}
		reports = append(reports, v)
	}
	ai := map[string][]selectionDecision{}
	for _, name := range []string{"GPT", "Claude", "Antigravity"} {
		ai[name] = s.decisions.history(name)
	}
	writeJSON(w, 200, map[string]any{"ai_decisions": ai, "groups": reports, "decision_fault": s.decisions.fault(), "fault": c.invalid})
}
func (s *Server) monitorSmart(ctx context.Context) {
	if s.smart == nil {
		return
	}
	timer := time.NewTimer(35 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			start := time.Now()
			s.smartRound(ctx)
			timer.Reset(max(time.Second, time.Minute-time.Since(start)))
		}
	}
}
func (s *Server) smartRound(parent context.Context) {
	c := s.smart
	if !c.work.TryLock() {
		return
	}
	defer c.work.Unlock()
	if c.invalid {
		return
	}
	ctx, stop := context.WithTimeout(parent, 48*time.Second)
	defer stop()
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		return
	}
	gs, err := s.fetchProxyGroups(ctx, cfg)
	if err != nil {
		return
	}
	snap, err := s.fetchProxyHealth(ctx, cfg)
	if err != nil {
		return
	}
	by := aiGroups(gs)
	now := time.Now()
	c.tick++
	c.mu.Lock()
	for k, v := range c.data.Speed {
		if now.Unix()-v.At > 7200 {
			delete(c.data.Speed, k)
		}
	}
	c.trend.Days = slices.DeleteFunc(c.trend.Days, func(d aiDay) bool { return d.Day < dayOf(now).AddDate(0, 0, -29).Unix() })
	c.mu.Unlock()
	for _, service := range mihomo.SmartServices {
		p := c.setting(service)
		if p.Mode == "manual" || ctx.Err() != nil || c.invalid {
			continue
		}
		route, ok := smartRoute(by, service, p)
		if !ok {
			delete(c.fail.streak, service)
			continue
		}
		s.smartCheck(ctx, cfg, p, route, by, snap.Proxies, now)
	}
	c.mu.Lock()
	c.save()
	c.mu.Unlock()
}
func classifyProbe(v mihomo.AIResult) (string, int64) {
	switch {
	case v.Limited || v.Code == 429:
		return "limited", 0
	case v.Challenge || v.Code == 403 || v.Code == 401 || v.Code == 451:
		return "denied", 0
	case v.Code == -1:
		return "connection_error", 0
	case v.Code >= 500:
		return "server_error", 0
	case v.Code >= 200 && v.Code < 300 && v.MS > 0:
		return "ok", v.MS
	default:
		return "unknown", 0
	}
}
func smartProbe(ctx context.Context, cfg config.Config, r aiRoute, n mihomo.ProxyHealth, target string) (string, int64) {
	return classifyProbe(mihomo.CheckAIProvider(ctx, cfg, r.selector, target, n))
}

// 只有当前出口能决定整轮目标。候选、复核和切换验证不自行改变地址。
func primaryProbe(ctx context.Context, cfg config.Config, r aiRoute, n mihomo.ProxyHealth, target string) (string, string, int64, string) {
	state, ms := smartProbe(ctx, cfg, r, n, target)
	if target != "github" || state == "ok" || ctx.Err() != nil {
		return target, state, ms, ""
	}
	fallback, elapsed := smartProbe(ctx, cfg, r, n, "github-static")
	// 主站明确拒绝时，单一备用站网络异常不足以判定节点失效。
	if !hardFailure(state) && hardFailure(fallback) {
		fallback = state
		elapsed = 0
	}
	return "github-static", fallback, elapsed, state
}
func (c *smartCenter) record(r aiRoute, n mihomo.ProxyHealth, state string, ms int64) {
	if state != "ok" && !hardFailure(state) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.trend.add(dayOf(time.Now()).Unix(), r.service, n, state == "ok", ms)
}
func (s *Server) smartCheck(ctx context.Context, cfg config.Config, p smartConfig, r aiRoute, by map[string]mihomo.ProxyGroup, nodes []mihomo.ProxyHealth, now time.Time) {
	c := s.smart
	at := now.Unix()
	idx := slices.IndexFunc(nodes, func(n mihomo.ProxyHealth) bool { return n.ProbeID == r.probeID && n.Provider != "" && n.Name == r.leaf })
	if idx < 0 {
		return
	}
	active := nodes[idx]
	targets := smartTargets[r.service]
	target := targets[(c.tick-1)%len(targets)]
	// 同一个服务的候选对照用固定主目标；平时轮询该模板的其他目标。
	if at-c.trend.last[r.service] >= 600 {
		target = targets[0]
	}
	target, state, ms, fallback := primaryProbe(ctx, cfg, r, active, target)
	c.record(r, active, state, ms)
	report := smartReport{Fallback: fallback, At: at, MS: ms, State: state, Target: target}
	defer func() { c.mu.Lock(); c.latest[r.service] = report; c.mu.Unlock() }()
	managed := p.Mode == "managed"
	x := aiSample{At: at, ID: r.service, Status: state, First: ms, Chain: []string{r.service, r.selector, r.leaf}}
	urgent := managed && c.fail.ready(r, aiTarget{ID: r.service, Group: r.service}, x)
	report.Pending = min(c.fail.streak[r.service].n, 3)
	if managed && r.selection == r.region && c.quarantine["init/"+r.service] <= at && state == "ok" && ms <= 3000 && active.Status == "reachable" && s.sameAIRoute(ctx, cfg, r, active) {
		s.smartSwitch(ctx, cfg, r, active, target, ms, ms, "initial")
		return
	}
	if !urgent && at-c.trend.last[r.service] < 600 {
		return
	}
	c.trend.last[r.service] = at
	d := &selectionDecision{At: at, Current: r.leaf, Target: target, Baseline: ms, Fallback: fallback}
	trace := managed && p.Optimize && !urgent
	if trace {
		defer s.decisions.log(r.service, d)
		if state != "ok" {
			d.Result = state
		} else if !c.fail.available(r, at) {
			d.Result = "cooldown"
		}
	}
	candidates := r.candidates(by, nodes)
	s.aiHealth.mu.Lock()
	quality := s.aiHealth.quality.Ranks["GPT"]

	s.aiHealth.mu.Unlock()
	ranks := map[string]qualityRank{}
	for _, v := range quality {
		ranks[v.ID] = v
	}
	candidates = slices.DeleteFunc(candidates, func(n mihomo.ProxyHealth) bool {
		q := ranks[n.ProbeID]
		return q.Until != 0 || c.quarantine[r.service+"/"+n.ProbeID] > at
	})
	// 只有普通测速字段可跨服务共享，不能使用 GPT 的服务分数给其他组排序。
	scores := map[string]int{}
	for _, n := range candidates {
		q := ranks[n.ProbeID]
		cost := n.DelayMS + q.Jitter
		for _, d := range c.trend.Days {
			if d.Day == dayOf(now).Unix() && d.Service == r.service && d.ID == n.ProbeID && d.Samples >= 3 {
				cost += 1000*(d.Samples-d.OK)/d.Samples + int(d.Sum/int64(max(d.Measured, 1)))/3
			}
		}
		if mediaService(r.service) {
			cost -= s.smartQuality(r, n, now).Score * 8
		}
		scores[n.ProbeID] = cost
	}
	sort.SliceStable(candidates, func(i, j int) bool { return scores[candidates[i].ProbeID] < scores[candidates[j].ProbeID] })
	if !urgent && state == "ok" {
		s.measureMedia(ctx, cfg, r, active, candidates, at)
	}
	for _, n := range candidates[:min(len(candidates), 3)] {
		if ctx.Err() != nil {
			d.Result = "interrupted"
			return
		}
		status, delay := smartProbe(ctx, cfg, r, n, target)
		c.record(r, n, status, delay)
		if hardFailure(status) {
			c.quarantine[r.service+"/"+n.ProbeID] = at + 600
		}
		if !managed {
			continue
		}
		reason := "optimize"
		base := ms
		if urgent {
			reason = "failure"
			base = 0
			if state == "ok" {
				reason = "slow"
				base = ms
			}
			if status != "ok" || !improved(base, delay) {
				continue
			}
		} else {
			q, a := ranks[n.ProbeID], ranks[r.probeID]
			if !trace {
				continue
			}
			x := d.candidate(n.Name, n.Provider)
			x.MS = delay
			if state != "ok" {
				x.Reasons = append(x.Reasons, "baseline")
			}
			if status != "ok" {
				x.Reasons = append(x.Reasons, status)
			}
			if q.Count < 5 || a.Count < 5 {
				x.Reasons = append(x.Reasons, "samples")
			} else if q.OK*a.Count < a.OK*q.Count {
				x.Reasons = append(x.Reasons, "reliability")
			}
			if mediaService(r.service) && s.smartQuality(r, n, now).Score < s.smartQuality(r, active, now).Score {
				x.Reasons = append(x.Reasons, "media")
			}
			if !c.fail.available(r, at) {
				x.Reasons = append(x.Reasons, "cooldown")
			}
			key := aiPair{r, target, n.ProbeID}
			pass := c.trend.better(key, at, ms, delay, len(x.Reasons) == 0)
			x.explain(ms, pass, c.trend.wins[key].n)
			if !pass {
				continue
			}
		}
		verified, again := smartProbe(ctx, cfg, r, n, target)
		if verified != "ok" || !improved(base, again) || reason == "optimize" && again*10 > base*6 {
			if trace {
				d.Candidates[len(d.Candidates)-1].Reasons = []string{"recheck"}
				delete(c.trend.wins, aiPair{r, target, n.ProbeID})
			}
			continue
		}
		d.Result = s.smartSwitch(ctx, cfg, r, n, target, base, max(again, delay), reason)
		return
	}
}
func (s *Server) smartSwitch(ctx context.Context, cfg config.Config, r aiRoute, n mihomo.ProxyHealth, target string, base, delay int64, reason string) string {
	c := s.smart
	if ctx.Err() != nil || !s.sameAIRoute(ctx, cfg, r, n) {
		return "route_changed"
	}
	e := aiSwitch{At: time.Now().Unix(), Service: r.service, Region: r.region, Target: target, From: r.leaf, To: n.Name, Reason: reason, State: "pending", Baseline: base, Candidate: delay}
	c.mu.Lock()
	if reason != "initial" {
		c.fail.Events = append([]aiSwitch{e}, c.fail.Events...)
		c.fail.Events = slices.DeleteFunc(c.fail.Events, func(v aiSwitch) bool { return e.At-v.At >= 86400 })
	}
	saved := c.save()
	c.mu.Unlock()
	if !saved {
		return "storage"
	}
	if !s.sameAIRoute(ctx, cfg, r, n) {
		if reason != "initial" {
			c.mu.Lock()
			c.fail.Events = c.fail.Events[1:]
			c.save()
			c.mu.Unlock()
		}
		return "route_changed"
	}
	_ = mihomo.SelectProxyGroup(ctx, cfg, r.selector, n.Name)
	confirm, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	after := r
	after.leaf = n.Name
	after.selection = n.Name
	after.probeID = n.ProbeID
	e.State = "unconfirmed"
	if s.sameAIRoute(confirm, cfg, after, n) {
		state, ms := smartProbe(confirm, cfg, r, n, target)
		e.After = ms
		if state == "ok" && (reason == "initial" && ms <= 3000 || reason != "initial" && improved(base, ms)) {
			e.State = "switched"
		} else if s.sameAIRoute(confirm, cfg, after, n) && mihomo.SelectProxyGroup(confirm, cfg, r.selector, r.selection) == nil {
			gs, err := s.fetchProxyGroups(confirm, cfg)
			if err == nil && aiGroups(gs)[r.selector].Selected == r.selection {
				e.State = "rolled_back"
			}
		}
	}
	delete(c.fail.streak, r.service)
	if reason == "initial" {
		if e.State != "switched" {
			c.quarantine["init/"+r.service] = time.Now().Unix() + 300
		}
		return e.State
	}
	c.mu.Lock()
	c.fail.Events[0] = e
	c.save()
	c.mu.Unlock()
	s.bark.notify("smart", r.service+" · "+map[string]string{"switched": "智能切换已验证", "rolled_back": "复测未通过，已回退", "unconfirmed": "切换结果待核实"}[e.State])
	return e.State
}

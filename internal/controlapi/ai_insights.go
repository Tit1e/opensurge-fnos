package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type aiDay struct {
	Day      int64  `json:"day"`
	Service  string `json:"service"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Samples  int    `json:"samples"`
	OK       int    `json:"ok"`
	Sum      int64  `json:"sum"`
	Measured int    `json:"measured"`
}
type aiPair struct {
	route             aiRoute
	target, candidate string
}
type aiWin struct {
	at int64
	n  int
}
type aiInsights struct {
	Days    []aiDay
	wins    map[aiPair]aiWin
	last    map[string]int64
	invalid bool
}

func (m *aiMonitor) loadInsights() {
	h := &m.insights
	h.last = map[string]int64{}
	if err := readJSON(filepath.Join(m.dir, "node-days.json"), &h.Days); err != nil && !errors.Is(err, os.ErrNotExist) {
		h.invalid = true
		h.Days = nil
		m.warning = "node-days"
	}
}
func (m *aiMonitor) saveInsights() {
	h := &m.insights
	if h.invalid {
		return
	}
	raw, _ := json.Marshal(h.Days)
	if writeAtomic(filepath.Join(m.dir, "node-days.json"), raw, 0600) != nil {
		m.warning = "node-days"
		h.invalid = true
	}
}
func (h *aiInsights) add(day int64, service string, n mihomo.ProxyHealth, ok bool, ms int64) {
	if n.ProbeID == "" || n.Provider == "" {
		return
	}
	i := slices.IndexFunc(h.Days, func(d aiDay) bool {
		return d.Day == day && d.Service == service && d.ID == n.ProbeID && d.Provider == n.Provider && d.Name == n.Name
	})
	if i < 0 {
		i = len(h.Days)
		h.Days = append(h.Days, aiDay{Day: day, Service: service, ID: n.ProbeID, Provider: n.Provider, Name: n.Name})
	}
	d := &h.Days[i]
	d.Samples++
	if ok {
		d.OK++
		if ms > 0 {
			d.Measured++
			d.Sum += ms
		}
	}
}
func (h *aiInsights) summary(now time.Time) map[string][]aiDay {
	out := map[string][]aiDay{}
	for _, d := range h.Days {
		if d.Day >= dayOf(now).AddDate(0, 0, -29).Unix() {
			out[d.Service] = append(out[d.Service], d)
		}
	}
	return out
}
func (m *aiMonitor) observeAI(rows []aiSample, nodes []mihomo.ProxyHealth, now time.Time) {
	h := &m.insights
	if h.invalid {
		return
	}
	today := dayOf(now)
	h.Days = slices.DeleteFunc(h.Days, func(d aiDay) bool { return d.Day < today.AddDate(0, 0, -29).Unix() || d.Day > today.Unix() })
	for _, x := range rows {
		if x.Manual || len(x.Chain) == 0 || x.Provider == "" || (!goodAI(x.Status) && !hardFailure(x.Status)) {
			continue
		}
		i := slices.IndexFunc(aiTargets, func(t aiTarget) bool { return x.ID == t.ID })
		if i < 0 {
			continue
		}
		service := aiTargets[i].Group
		if !slices.Contains(x.Chain, service) {
			continue
		}
		for _, n := range nodes {
			if n.Provider == x.Provider && n.Name == x.Chain[len(x.Chain)-1] {
				h.add(today.Unix(), service, n, goodAI(x.Status), x.First)
				break
			}
		}
	}
	m.saveInsights()
}

// 三轮独立对照，冷启动、路由变化或样本间隔过长均重新积累。
func (h *aiInsights) better(k aiPair, now, base, ms int64, stable bool) bool {
	if h.wins == nil {
		h.wins = map[aiPair]aiWin{}
	}
	for name, v := range h.wins {
		if now-v.at > 900 {
			delete(h.wins, name)
		}
	}
	if !stable || base < 800 || ms <= 0 || ms*10 > base*6 {

		delete(h.wins, k)
		return false
	}
	v := h.wins[k]
	if now-v.at < 590 {
		return false
	}
	v.at = now
	v.n++
	h.wins[k] = v
	return v.n >= 3
}
func (s *Server) optimizeAI(ctx context.Context, cfg config.Config, by map[string]mihomo.ProxyGroup, nodes []mihomo.ProxyHealth, rows []aiSample) {
	m := s.aiHealth
	h := &m.insights
	if !m.quality.Policy.Optimize || h.invalid || m.fail.blocked {
		return
	}
	now := time.Now()
	at := now.Unix()
	// 每分钟最多评估一个服务，优先使用固定 API 入口，避免浏览器验证页触发误切。
	for _, id := range []string{"openai", "anthropic", "cloudcode"} {
		i := slices.IndexFunc(aiTargets, func(t aiTarget) bool { return t.ID == id })
		if i < 0 {
			continue
		}
		t := aiTargets[i]
		r, ok := currentAI(by, t.Group)
		if !ok || !m.enabled[t.Group] || at-h.last[t.Group] < 600 {
			continue
		}
		j := slices.IndexFunc(rows, func(x aiSample) bool { return x.ID == t.ID && !x.Manual })
		if j < 0 {
			continue
		}
		x := rows[j]
		d := &selectionDecision{At: at, Target: id, Current: r.leaf, Baseline: x.First}
		if !m.fail.available(r, at) {
			d.Result = "cooldown"
			s.decisions.log(t.Group, d)
			continue
		}
		if !goodAI(x.Status) || x.First <= 0 || len(x.Chain) < 3 || x.Chain[len(x.Chain)-1] != r.leaf || !slices.Contains(x.Chain, t.Group) || !slices.Contains(x.Chain, r.selector) {
			d.Result = "baseline"
			s.decisions.log(t.Group, d)
			continue
		}
		active := m.quality.lookup(t.Group, r.probeID)
		if active.Count < 5 || active.Provider == "" || active.Provider != x.Provider {
			d.Result = "samples"
			s.decisions.log(t.Group, d)
			continue
		}
		h.last[t.Group] = at
		defer s.decisions.log(t.Group, d)
		for _, n := range m.rankedCandidates(r, by, nodes) {
			if ctx.Err() != nil {
				d.Result = "interrupted"
				return
			}

			q := m.quality.lookup(t.Group, n.ProbeID)
			if q.Count < 5 || q.OK*active.Count < active.OK*q.Count {
				if len(d.Candidates) > 0 {
					continue
				}
				if q.Count < 5 {
					d.Result = "samples"
				} else {
					d.Result = "reliability"
				}
				continue
			}
			d.Result = ""
			vlog := d.candidate(n.Name, n.Provider)
			k := aiPair{r, id, n.ProbeID}
			v := mihomo.CheckAIProvider(ctx, cfg, r.selector, id, n)
			ok := goodAI(aiStatus(id, v.Code, v.Challenge, "")) && v.MS > 0
			if !s.sameAIRoute(ctx, cfg, r, n) {
				d.Result = "route_changed"
				vlog.Reasons = []string{"route_changed"}
				return
			}
			if ok || v.Code == -1 || v.Code >= 500 {
				m.mu.Lock()
				h.add(dayOf(now).Unix(), t.Group, n, ok, v.MS)
				m.saveInsights()
				m.mu.Unlock()
			}
			if ok {
				vlog.MS = v.MS
			} else {
				state, _ := classifyProbe(v)
				if state == "ok" {
					state = "unknown"
				}
				vlog.Reasons = []string{state}
			}
			qualified := h.better(k, at, x.First, v.MS, ok)
			vlog.explain(x.First, qualified, h.wins[k].n)
			if !qualified || h.invalid {
				continue
			}
			// 复核其他入口和独立候选。异常切换始终先于主动优化。
			if slices.ContainsFunc(rows, func(sample aiSample) bool {
				return hardFailure(sample.Status) && slices.Contains(sample.Chain, t.Group)
			}) {
				d.Result = "other_fault"
				return
			}
			ms, pass := testAlternative(ctx, cfg, r, t, n, x.First)
			if !pass || ms*10 > x.First*6 || !s.sameAIRoute(ctx, cfg, r, n) {
				d.Result = "recheck"
				delete(h.wins, k)
				return
			}
			event := aiSwitch{At: time.Now().Unix(), Service: r.service, Target: t.ID, Region: r.region, From: r.leaf, To: n.Name, State: "pending", Reason: "optimize", Baseline: x.First, Candidate: ms, Score: q.Score}
			if !m.saveSwitch(event, false) {
				d.Result = "storage"
				return
			}
			event.State, event.After = s.commitAI(ctx, cfg, r, t, n, x.First)
			d.Result = event.State
			m.saveSwitch(event, true)
			s.bark.aiResult(event)
			m.fail.reset(t.Group)
			h.wins = nil
			return
		}
		return
	}
}

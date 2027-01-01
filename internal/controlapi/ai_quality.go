package controlapi

import (
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"open-mihomo-gateway/internal/mihomo"
)

type qualityPolicy struct {
	Optimize bool    `json:"optimize"`
	MaxRate  float64 `json:"max_rate"`
	Prefer   string  `json:"prefer"`
}
type qualityHour struct {
	Hour                       int64
	N, OK, Sum, Delta, Changes int
}
type qualityNode struct {
	Last                  string
	Delay, Failures, Pass int
	Until                 int64
	Hours                 []qualityHour
}
type qualityRank struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Provider string  `json:"provider"`
	Score    int     `json:"score"`
	Count    int     `json:"count"`
	OK       int     `json:"ok"`
	Delay    int     `json:"delay"`
	Jitter   int     `json:"jitter"`
	Rate     float64 `json:"rate"`
	Until    int64   `json:"until"`
	Samples  int     `json:"samples"`
	First    int     `json:"first"`
	Failures int     `json:"failures"`
}
type qualityBook struct {
	Nodes  map[string]*qualityNode
	Policy qualityPolicy
	Ranks  map[string][]qualityRank
}

func (q *qualityBook) lookup(service, id string) qualityRank {
	for _, r := range q.Ranks[service] {
		if r.ID == id {
			return r
		}
	}
	return qualityRank{}
}
func (m *aiMonitor) loadQuality() {
	q := &m.quality
	_ = readJSON(filepath.Join(m.dir, "quality-policy.json"), &q.Policy)
	if readJSON(filepath.Join(m.dir, "quality.json"), &q.Nodes) != nil || q.Nodes == nil {
		q.Nodes = map[string]*qualityNode{}
	}
}

var rateRE = regexp.MustCompile(`(?i)(?:倍率[:： ]*|[x×] *)([0-9]+(?:\.[0-9]+)?)|(?:^|[ |\[])(([0-9]+)(?:\.[0-9]+)?)[x×](?:$|[ |\]])`)

func nodeRate(name string) float64 {
	m := rateRE.FindStringSubmatch(name)
	if len(m) == 0 {
		return 0
	}
	n, _ := strconv.ParseFloat(m[1]+m[2], 64)
	if math.IsInf(n, 0) {
		return 0
	}
	return n
}
func (q *qualityNode) add(p mihomo.ProxyHealth, now int64) {
	for len(q.Hours) > 0 && q.Hours[0].Hour <= now/3600-24 {
		q.Hours = q.Hours[1:]
	}
	if p.TestedAt == q.Last || p.TestedAt == "" || p.Status != "reachable" && p.Status != "unreachable" {
		return
	}
	ts, err := time.Parse(time.RFC3339Nano, p.TestedAt)
	if err != nil || now-ts.Unix() > 180 || ts.Unix() > now+5 {
		return
	}
	if last, e := time.Parse(time.RFC3339Nano, q.Last); e == nil {
		if !ts.After(last) {
			return
		}
		if ts.Sub(last) > 180*time.Second {
			q.Pass = 0
			q.Failures = 0
		}
	}
	q.Last = p.TestedAt
	if len(q.Hours) == 0 || q.Hours[len(q.Hours)-1].Hour != now/3600 {
		q.Hours = append(q.Hours, qualityHour{Hour: now / 3600})
	}
	h := &q.Hours[len(q.Hours)-1]
	h.N++
	if p.Status != "reachable" || p.DelayMS <= 0 {
		q.Pass = 0
		q.Failures++
		if q.Failures >= 3 {
			q.Until = now + 600
		}
		return
	}
	q.Failures = 0
	q.Pass++
	if q.Pass >= 2 && now >= q.Until {
		q.Until = 0
	}
	h.OK++
	h.Sum += p.DelayMS
	if q.Delay > 0 {
		h.Delta += int(math.Abs(float64(q.Delay - p.DelayMS)))
		h.Changes++
	}
	q.Delay = p.DelayMS
}

type aiStats struct{ n, ok, first, measured, fail int }

func (q *qualityNode) rank(p mihomo.ProxyHealth, a aiStats) qualityRank {
	r := qualityRank{ID: p.ProbeID, Name: p.Name, Provider: p.Provider, Rate: nodeRate(p.Name), Samples: a.n, Until: q.Until, First: a.first / max(a.measured, 1)}
	changes := 0
	for _, h := range q.Hours {
		r.Count += h.N
		r.OK += h.OK
		r.Delay += h.Sum
		r.Jitter += h.Delta
		changes += h.Changes
	}
	r.Delay /= max(1, r.OK)
	r.Jitter /= max(1, changes)
	r.Failures = r.Count - r.OK + a.fail
	// 无服务样本时采用中性先验，避免仅因没有探测就排到最前；同名机场不合并。
	score := 30*float64(r.OK+3)/float64(r.Count+4) + 25*float64(a.ok+3)/float64(a.n+4)
	delay := r.Delay
	if delay == 0 {
		delay = max(p.DelayMS, 300)
	}
	first := r.First
	if first == 0 {
		first = 1200
	}
	score += 15*math.Max(0, 1-float64(delay)/1500) + 10*math.Max(0, 1-float64(first)/5000) + 10*math.Max(0, 1-float64(r.Jitter)/500) + 5/float64(1+r.Failures)
	rate := r.Rate
	if rate == 0 {
		rate = 1
	}
	score += 5 / math.Max(1, rate)
	r.Score = int(math.Round(score))
	return r
}
func (m *aiMonitor) updateQuality(nodes []mihomo.ProxyHealth, now int64) {
	q := &m.quality
	stats := map[[3]string]aiStats{}
	groups := map[string]string{}
	for _, t := range aiTargets {
		groups[t.ID] = t.Group
	}
	for _, x := range m.history {
		if x.At <= now-86400 || len(x.Chain) == 0 || x.Provider == "" || groups[x.ID] == "" || x.Manual {
			continue
		}
		key := [3]string{groups[x.ID], x.Provider, x.Chain[len(x.Chain)-1]}
		a := stats[key]
		if !goodAI(x.Status) && !hardFailure(x.Status) {
			continue
		}
		a.n++
		if goodAI(x.Status) {
			a.ok++
			if x.First > 0 {
				a.measured++
				a.first += int(x.First)
			}
		} else {
			a.fail++
		}
		stats[key] = a
	}
	next := map[string]*qualityNode{}
	q.Ranks = map[string][]qualityRank{}
	for _, p := range nodes {
		if p.Provider == "" || p.ProbeID == "" || !p.Probeable {
			continue
		}
		entry := q.Nodes[p.ProbeID]
		if entry == nil {
			entry = &qualityNode{}
		}
		entry.add(p, now)
		next[p.ProbeID] = entry
		for _, g := range []string{"GPT", "Claude", "Antigravity"} {
			r := entry.rank(p, stats[[3]string{g, p.Provider, p.Name}])
			q.Ranks[g] = append(q.Ranks[g], r)
		}
	}
	for _, r := range q.Ranks {
		sort.SliceStable(r, func(i, j int) bool { return r[i].Score > r[j].Score })
	}
	if len(next) > 0 {
		q.Nodes = next
		raw, _ := json.Marshal(next)
		if writeAtomic(filepath.Join(m.dir, "quality.json"), raw, 0600) != nil {
			m.warning = "quality"
		}
	}
}
func hardFailure(state string) bool {
	return state == "timeout" || state == "tls_error" || state == "connection_error" || state == "server_error"
}
func (m *aiMonitor) rankedCandidates(r aiRoute, by map[string]mihomo.ProxyGroup, nodes []mihomo.ProxyHealth) []mihomo.ProxyHealth {
	policy := m.quality.Policy
	var out []mihomo.ProxyHealth
	scores := map[string]int{}
	for _, n := range r.candidates(by, nodes) {
		v := m.quality.lookup(r.service, n.ProbeID)
		if v.Until != 0 || policy.MaxRate > 0 && v.Rate > policy.MaxRate {
			continue
		}
		scores[n.ProbeID] = v.Score
		if policy.Prefer == n.Provider {
			scores[n.ProbeID] += 5
		}
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool { return scores[out[i].ProbeID] > scores[out[j].ProbeID] })
	return out[:min(3, len(out))]
}

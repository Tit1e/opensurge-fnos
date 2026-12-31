package controlapi

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"
)

type checkMonitor struct {
	run       sync.Mutex
	mu        sync.Mutex
	last      time.Time
	scheduled map[string]checkItem
	manual    []checkItem
}

type deliveryStreak struct {
	bad, good int
	alerted   bool
}
type deliveryWatch map[string]*deliveryStreak

// 仅对本轮实际检查的项目计数。多个下游随同一故障失败时只通知一次。
func (w deliveryWatch) observe(rows []checkItem) string {
	active := func() bool {
		for _, v := range w {
			if v.alerted {
				return true
			}
		}
		return false
	}
	before := active()
	first := ""
	for i, x := range rows {
		v := w[x.ID]
		if v == nil {
			v = &deliveryStreak{}
			w[x.ID] = v
		}
		switch x.State {
		case "ok":
			v.bad = 0
			v.good++
			if v.good >= 2 {
				v.alerted = false
			}
		case "unknown":
			v.bad = 0
			v.good = 0
		default:
			v.good = 0
			v.bad++
			if v.bad >= 3 && !v.alerted {
				v.alerted = true
				if first == "" {
					first = x.ID
				}
			}
		}
		rows[i].Failures = v.bad
	}
	if !before && active() {
		return checkSummary(first) + " 连续异常，请查看网络体检"
	}
	if before && !active() {
		return "订阅分发告警已恢复"
	}
	return ""
}
func (w deliveryWatch) retry() bool {
	for _, v := range w {
		if v.bad > 0 || v.alerted {
			return true
		}
	}
	return false
}

func (s *Server) monitorDelivery(ctx context.Context) {
	m := &s.checkup
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var prev deliveryConfig
	var mode string
	generation := -1
	watch := deliveryWatch{}
	round := 0
	for {
		m.run.Lock()
		d, state := loadDelivery(s.store.Dir())
		b := s.bark
		b.mu.Lock()
		gen := b.generation
		b.mu.Unlock()
		changed := state != mode || d.Host != prev.Host || d.Devices["iphone"] != prev.Devices["iphone"] || d.Devices["mac"] != prev.Devices["mac"]
		// 配置修复后保留已有告警，等待两轮有效检查再发恢复通知。
		fixed := mode == "invalid_config" && state == "ok" && watch["settings"] != nil && watch["settings"].alerted && gen == generation
		if changed || gen != generation {
			watch = deliveryWatch{}
			if fixed {
				watch["settings"] = &deliveryStreak{alerted: true}
			}
			generation = gen
			round = 0
		}
		if changed {
			prev = d
			mode = state
			m.mu.Lock()
			m.scheduled = map[string]checkItem{}
			m.manual = nil
			m.mu.Unlock()
		}
		rows := []checkItem{{ID: "settings", State: state, At: time.Now().Unix()}}
		if state == "ok" {
			retry := watch.retry()
			if round%5 != 0 && !retry {
				d.Devices = nil
			}
			probe, cancel := context.WithTimeout(ctx, 40*time.Second)
			rows = newCheckClient().delivery(probe, d, s.deliveryLinks(), round%10 == 0 || retry, round%30 == 0 || retry)
			cancel()
		}
		if ctx.Err() == nil {
			if state != "disabled" {
				samples := rows
				if state == "ok" && watch["settings"] != nil {
					samples = append(rows, checkItem{ID: "settings", State: "ok"})
				}
				if msg := watch.observe(samples); msg != "" {
					b.notify("subscriptions", msg)
				}
				rows = samples[:len(rows)]
			}
			m.mu.Lock()
			for _, x := range rows {
				m.scheduled[x.ID] = x
			}
			m.mu.Unlock()
		}
		m.run.Unlock()
		round++
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Server) handleCheckup(w http.ResponseWriter, r *http.Request) {
	m := &s.checkup
	if r.Method == http.MethodPost {
		if !m.run.TryLock() {
			writeError(w, 409, "busy", "busy")
			return
		}
		defer m.run.Unlock()
		if time.Since(m.last) < 15*time.Second {
			writeError(w, 429, "busy", "busy")
			return
		}
		m.last = time.Now()
		ctx, cancel := context.WithTimeout(r.Context(), 42*time.Second)
		defer cancel()
		d, state := loadDelivery(s.store.Dir())
		var delivery []checkItem
		var wg sync.WaitGroup
		if state == "ok" {
			wg.Add(1)
			go func() { defer wg.Done(); delivery = newCheckClient().delivery(ctx, d, s.deliveryLinks(), true, true) }()
		} else {
			delivery = []checkItem{{ID: "settings", State: state, At: m.last.Unix()}}
		}
		rows := s.networkChecks(ctx)
		wg.Wait()
		if r.Context().Err() != nil {
			return
		}
		m.mu.Lock()
		m.manual = append(rows, delivery...)
		m.mu.Unlock()
	}
	m.mu.Lock()
	rows := make([]checkItem, 0, len(m.scheduled))
	for _, x := range m.scheduled {
		rows = append(rows, x)
	}
	manual := m.manual
	m.mu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	writeJSON(w, 200, map[string]any{"scheduled": rows, "manual": manual, "schema_version": SchemaVersion})
}

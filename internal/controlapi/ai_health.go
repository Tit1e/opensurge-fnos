package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"open-mihomo-gateway/internal/config"
)

type aiMonitor struct {
	retryStable map[string]time.Time
	mu          sync.Mutex
	progress    map[string]int
	custom      []aiTarget
	lastManual  time.Time
	insights    aiInsights
	quality     qualityBook
	fail        aiFailover
	dir         string
	enabled     map[string]bool
	history     []aiSample
	busy        bool
	last        time.Time
	warning     string
	probe       func(context.Context, config.Config, aiTarget) aiSample
}

// 每小时一个文件，按 25 个槽轮换，避免每分钟重写整个 24 小时的记录。
func (m *aiMonitor) bucket(hour int64) string {
	return filepath.Join(m.dir, "week-"+strconv.FormatInt(hour%169, 10)+".json")
}

func newAIMonitor(store string) *aiMonitor {
	m := &aiMonitor{retryStable: map[string]time.Time{}, dir: filepath.Join(store, "ai-health"), enabled: map[string]bool{"GPT": true, "Claude": true, "Antigravity": true}, probe: probeAI}
	m.loadFailover()
	m.loadQuality()
	m.loadInsights()
	m.loadExtra()
	data, err := os.ReadFile(filepath.Join(m.dir, "settings.json"))
	if !errors.Is(err, os.ErrNotExist) {
		var settings map[string]bool
		if err != nil || json.Unmarshal(data, &settings) != nil || len(settings) != len(m.enabled) {
			settings = nil
			m.warning = "settings"
		}
		for k := range m.enabled {
			v, ok := settings[k]
			if !ok {
				m.warning = "settings"
			}
			m.enabled[k] = v
		}
		if m.warning != "" {
			for k := range m.enabled {
				m.enabled[k] = false
			}
		}
	}
	now := time.Now().Unix()
	for hour := now/3600 - 168; hour <= now/3600; hour++ {
		raw, err := os.ReadFile(m.bucket(hour))
		if errors.Is(err, os.ErrNotExist) {
			raw, err = os.ReadFile(filepath.Join(m.dir, strconv.FormatInt(hour%25, 10)+".json"))
		}
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var rows []aiSample
		if err != nil || json.Unmarshal(raw, &rows) != nil {
			m.warning = "history"
			continue
		}
		for _, r := range rows {
			if r.At/3600 == hour && r.At > now-7*86400 && r.At <= now {
				m.history = append(m.history, r)
			}
		}
	}
	return m
}

func (m *aiMonitor) record(rows []aiSample, now int64) {
	m.history = slices.DeleteFunc(m.history, func(x aiSample) bool { return x.At <= now-7*86400 || x.At > now })
	m.history = append(m.history, rows...)
	hours := map[int64]bool{}
	for _, r := range rows {
		hours[r.At/3600] = true
	}
	for hour := range hours {
		var part []aiSample
		for _, x := range m.history {
			if x.At/3600 == hour {
				part = append(part, x)
			}
		}
		data, _ := json.Marshal(part)
		if writeAtomic(m.bucket(hour), data, 0600) != nil {
			m.warning = "history"
		}
	}
}

type aiReport struct {
	Progress int             `json:"progress"`
	Daily    [7]periodCount  `json:"daily"`
	Hourly   [24]periodCount `json:"hourly"`
	aiTarget
	Latest    *aiSample  `json:"latest,omitempty"`
	Count     int        `json:"count"`
	Reachable int        `json:"reachable"`
	Failures  int        `json:"failures"`
	History   []aiSample `json:"history,omitempty"`
}

func (m *aiMonitor) reports(detail string, now int64) []aiReport {
	reports := make([]aiReport, len(aiTargets)+len(m.custom))
	for i, t := range m.targets() {
		r := &reports[i]
		r.aiTarget = t
		if time.Since(m.last) < 100*time.Second {
			r.Progress = m.progress[t.ID]
		}
		for j := len(m.history) - 1; j >= 0; j-- {
			x := &m.history[j]
			if x.ID != t.ID || x.At <= now-7*86400 || x.At > now {
				continue
			}
			r.Daily[6-(now-x.At)/86400].add(*x)
			if x.At <= now-86400 {
				continue
			}
			r.Hourly[23-(now-x.At)/3600].add(*x)
			if r.Latest == nil {
				r.Latest = x
			}
			if detail == t.ID {
				r.History = append(r.History, *x)
			}
			if x.HTTP > 0 {
				r.Reachable++
			} else if r.Count == r.Failures {
				r.Failures++
			}
			r.Count++
		}
	}
	return reports
}

func (s *Server) monitorAI(ctx context.Context) {
	runAISchedule(ctx, func() { s.checkAIRound(ctx, "", true) })
}

func runAISchedule(ctx context.Context, check func()) {
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			start := time.Now()
			check()
			timer.Reset(max(time.Second, time.Minute-time.Since(start)))
		}
	}
}

func (s *Server) checkAI(ctx context.Context, id string) string {
	return s.checkAIRound(ctx, id, false)
}
func (s *Server) checkAIRound(parent context.Context, id string, scheduled bool) string {
	m := s.aiHealth
	m.mu.Lock()
	if m.busy || time.Since(m.last) < 10*time.Second {
		m.mu.Unlock()
		return "busy"
	}
	var targets []aiTarget
	for _, t := range m.targets() {
		if (id == "" && m.enabled[t.Group]) || id == t.ID {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		m.mu.Unlock()
		return "no_targets"
	}
	m.busy = true
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.busy = false; m.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(parent, 22*time.Second)
	defer cancel()
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		return "offline"
	}
	status, err := s.gatewayStatus(ctx, cfg)
	if err != nil || status.Gateway != "running" || !strings.HasPrefix(status.Mihomo, "running") {
		return "offline"
	}
	m.mu.Lock()
	m.last = time.Now()
	m.mu.Unlock()
	// 只读提供商归属，不调用 /delay、不刷新订阅、不写入任何策略或测速历史。
	names := map[string]string{}
	snapshot, healthErr := s.fetchProxyHealth(ctx, cfg)
	if healthErr == nil {
		for _, p := range snapshot.Proxies {
			if p.Provider != "" {
				if old, ok := names[p.Name]; ok && old != p.Provider {
					names[p.Name] = ""
				} else {
					names[p.Name] = p.Provider
				}
			}
		}
	}
	rows := make([]aiSample, len(targets))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	for i, t := range targets {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			x := m.probe(ctx, cfg, t)
			if len(x.Chain) > 0 {
				x.Provider = names[x.Chain[len(x.Chain)-1]]
			}
			x.Manual = !scheduled
			rows[i] = x
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return "interrupted"
	}
	m.mu.Lock()
	m.record(rows, time.Now().Unix())
	if scheduled && healthErr == nil {
		m.updateQuality(snapshot.Proxies, time.Now().Unix())
		m.observeAI(rows, snapshot.Proxies, time.Now())
	}
	m.mu.Unlock()
	if scheduled && healthErr == nil {
		s.failoverAI(parent, cfg, rows, snapshot.Proxies)
	}
	return ""
}

func (s *Server) handleAIHealth(w http.ResponseWriter, r *http.Request) {
	m := s.aiHealth
	if r.Method == http.MethodPost {
		var req struct {
			ID string `json:"id"`
		}
		if decodeJSON(r, &req, 1024) != nil {
			writeError(w, 400, "invalid_request", "Invalid target")
			return
		}
		if reason := s.checkAI(r.Context(), req.ID); reason != "" {
			writeError(w, 409, reason, reason)
			return
		}
	}
	modes := s.aiModes(r.Context())
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Method == http.MethodPut {
		var req struct {
			Group   string `json:"group"`
			Enabled *bool  `json:"enabled"`
		}
		if decodeJSON(r, &req, 1024) != nil || req.Enabled == nil {
			writeError(w, 400, "invalid_request", "Invalid settings")
			return
		}
		if _, ok := m.enabled[req.Group]; !ok {
			writeError(w, 400, "invalid_request", "Unknown group")
			return
		}
		if m.busy {
			writeError(w, 409, "busy", "busy")
			return
		}
		old := m.enabled[req.Group]
		m.enabled[req.Group] = *req.Enabled
		raw, _ := json.Marshal(m.enabled)
		if writeAtomic(filepath.Join(m.dir, "settings.json"), raw, 0600) != nil {
			m.enabled[req.Group] = old
			writeError(w, 500, "save_failed", "Cannot save settings")
			return
		}
		m.fail.reset(req.Group)
		m.insights.wins = nil
		m.progress = nil
		if m.warning == "settings" {
			m.warning = ""
		}
	}
	var decisions = map[string][]selectionDecision{}
	var history map[string][]aiDay
	if r.URL.Query().Has("detail") {
		history = m.insights.summary(time.Now())
		for group := range m.enabled {
			decisions[group] = s.decisions.history(group)
		}
	}
	writeJSON(w, 200, map[string]any{"schema_version": SchemaVersion, "busy": m.busy, "enabled": m.enabled, "warning": m.warning, "switch_blocked": m.fail.blocked, "modes": modes, "ranking": m.quality.Ranks, "long_term": history, "decisions": decisions, "decision_fault": s.decisions.fault(), "policy": m.quality.Policy, "switches": m.fail.Events, "targets": m.reports(r.URL.Query().Get("detail"), time.Now().Unix())})
}

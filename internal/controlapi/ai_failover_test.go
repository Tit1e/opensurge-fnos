package controlapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

func TestAIThresholdAndGuards(t *testing.T) {
	m := newAIMonitor(t.TempDir())
	r := aiRoute{service: "GPT", selector: "smart", leaf: "A"}
	target := aiTargets[0]
	x := aiSample{ID: target.ID, At: time.Now().Unix(), Chain: []string{"GPT", "smart", "A"}}
	for _, status := range []string{"forbidden", "challenge", "limited", "region", "auth_required", "unexpected", "dns_error", "ok", "redirect", "edge_only"} {
		x.Status = status
		for range 4 {
			x.At += 60
			if m.fail.ready(r, target, x) {
				t.Fatal(status)
			}
		}
	}
	x.Status = "timeout"
	for i := 1; i <= 3; i++ {
		x.At += 60
		if m.fail.ready(r, target, x) != (i == 3) {
			t.Fatalf("wrong threshold %d", i)
		}
	}
	x.At += 120
	if m.fail.ready(r, target, x) {
		t.Fatal("gap counted")
	}
	x.At += 60
	x.Chain = []string{"GPT", "manual", "A"}
	if m.fail.ready(r, target, x) {
		t.Fatal("manual route counted")
	}
}

func TestAIFailoverIsolation(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		code                        int
		manual, rollback, duplicate bool
		want                        string
		writes                      []string
	}{
		{"success", 401, false, false, false, "switched", []string{"B"}},
		{"blocked", 403, false, false, false, "no_candidate", nil},
		{"no healthy alternative", 503, false, false, false, "no_candidate", nil},
		{"revert", 401, false, true, false, "rolled_back", []string{"B", "JP 日本"}},
		{"operator intervenes", 401, true, false, false, "", nil},
		{"ambiguous member", 401, false, false, true, "no_candidate", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const region = "JP 日本"
			sel := mihomo.AISelector("GPT", region)
			dir := t.TempDir()
			m := newAIMonitor(dir)
			var mu sync.Mutex
			var writes []string
			parent, chosen := "JP 日本", region
			groups := func(context.Context, config.Config) ([]mihomo.ProxyGroup, error) {
				mu.Lock()
				defer mu.Unlock()
				child := mihomo.ProxyGroup{Name: sel, Type: "Selector", Selected: chosen, Options: []string{region, "A", "B", "foreign"}, OptionProbeIDs: []string{"", "a", "b", "x"}}
				if chosen == "B" {
					child.SelectedProbeID = "b"
				}
				if tc.duplicate {
					child.Options = append(child.Options, "B")
					child.OptionProbeIDs = append(child.OptionProbeIDs, "b2")
				}
				return []mihomo.ProxyGroup{{Name: "GPT", Type: "Selector", Selected: parent, Options: []string{region, sel}}, {Name: region, Type: "URLTest", Selected: "A", SelectedProbeID: "a", Options: []string{"A", "B"}, OptionProbeIDs: []string{"a", "b"}}, child}, nil
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				var req struct{ Name, Provider, Target string }
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("missing payload")
				}
				switch {
				case r.Method == "POST" && r.URL.Path == "/proxies/"+sel+"/ai-probe":
					if req.Name != "B" || req.Target != "openai" || req.Provider != "lab" {
						t.Error(req)
					}
					if tc.manual {
						parent = "DIRECT"
					}
					fmt.Fprintf(w, `{"code":%d}`, tc.code)
				case r.Method == "PUT" && r.URL.Path == "/proxies/"+sel:
					writes = append(writes, req.Name)
					chosen = req.Name
					w.WriteHeader(204)
				default:
					t.Errorf("unexpected API %s %s", r.Method, r.URL.Path)
					w.WriteHeader(400)
				}
			}))
			defer api.Close()
			s := &Server{aiHealth: m, fetchProxyGroups: groups}
			cfg := config.Default()
			cfg.Mihomo.APIAddr = api.URL
			m.probe = func(context.Context, config.Config, aiTarget) aiSample {
				if tc.rollback {
					return aiSample{Status: "timeout"}
				}
				return aiSample{Status: "auth_required", HTTP: 401, Chain: []string{"GPT", sel, "B"}}
			}
			nodes := []mihomo.ProxyHealth{{Name: "foreign", Provider: "lab", ProbeID: "x", DelayMS: 1, Status: "reachable"}, {Name: "B", Provider: "lab", ProbeID: "b", DelayMS: 20, Status: "reachable"}}
			x := aiSample{At: time.Now().Unix() - 360, ID: "openai", Status: "timeout", Chain: []string{"GPT", sel, region, "A"}}
			run := func() { x.At += 60; s.failoverAI(context.Background(), cfg, []aiSample{x}, nodes) }
			for range 3 {
				run()
			}
			if len(m.fail.Events) != 0 {
				t.Fatal("ordinary selector must never switch")
			}
			mu.Lock()
			parent = sel
			mu.Unlock()
			run()
			run()
			if len(m.fail.Events) != 0 {
				t.Fatal("premature switch")
			}
			run()
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(writes, tc.writes) {
				t.Fatalf("writes %v", writes)
			}
			if tc.want == "" {
				if len(m.fail.Events) != 0 {
					t.Fatal("should abandon")
				}
				return
			}
			restored := newAIMonitor(dir)
			if len(restored.fail.Events) != 1 || restored.fail.Events[0].State != tc.want {
				t.Fatalf("events %+v", restored.fail.Events)
			}
			r := aiRoute{service: "GPT", leaf: "A", selector: sel}
			for range 3 {
				x.At += 60
				if restored.fail.ready(r, aiTargets[1], x) {
					t.Fatal("lost cooldown")
				}
			}
		})
	}
}

func TestProactiveSelectionGuard(t *testing.T) {
	const region = "JP 日本"
	sel := mihomo.AISelector("GPT", region)
	m := newAIMonitor(t.TempDir())
	ctx := context.Background()
	cfg := config.Default()
	var mu sync.Mutex
	calls, writes := 0, 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/proxies/"+sel+"/ai-probe" && r.Method == "POST" {
			calls++
			fmt.Fprint(w, `{"code":401,"ms":350}`)
			return
		}
		if r.URL.Path == "/proxies/"+sel && r.Method == "PUT" {
			writes++
			w.WriteHeader(204)
			return
		}
		t.Errorf("unexpected request %v", r.Method)
	}))
	defer api.Close()
	cfg.Mihomo.APIAddr = api.URL
	groups := func(context.Context, config.Config) ([]mihomo.ProxyGroup, error) {
		mu.Lock()
		defer mu.Unlock()
		name, id := "A", "a"
		if writes > 0 {
			name, id = "B", "b"
		}
		return []mihomo.ProxyGroup{{Name: "GPT", Type: "Selector", Selected: sel}, {Name: region, Type: "URLTest", Selected: "A", SelectedProbeID: "a", Options: []string{"A", "B"}, OptionProbeIDs: []string{"a", "b"}}, {Name: sel, Type: "Selector", Selected: name, SelectedProbeID: id, Options: []string{region, "A", "B"}, OptionProbeIDs: []string{"", "a", "b"}}}, nil
	}
	s := Server{aiHealth: m, fetchProxyGroups: groups}
	m.probe = func(context.Context, config.Config, aiTarget) aiSample {
		return aiSample{Status: "auth_required", First: 380, Chain: []string{"GPT", sel, "B"}}
	}
	m.quality.Ranks = map[string][]qualityRank{"GPT": {{ID: "a", Provider: "lab", Count: 10, OK: 10}, {ID: "b", Provider: "lab", Count: 10, OK: 10}}}
	rows := []aiSample{{ID: "openai", Status: "auth_required", First: 1400, Provider: "lab", Chain: []string{"GPT", sel, "A"}}}
	nodes := []mihomo.ProxyHealth{{Name: "B", ProbeID: "b", Provider: "lab", Status: "reachable", DelayMS: 50}}
	run := func() { gs, _ := groups(ctx, cfg); s.optimizeAI(ctx, cfg, aiGroups(gs), nodes, rows) }
	run()
	if calls != 0 {
		t.Fatal("off by default")
	}
	m.quality.Policy.Optimize = true
	for i := 0; i < 3; i++ {
		m.insights.last["GPT"] = 0
		for k, v := range m.insights.wins {
			v.at -= 600
			m.insights.wins[k] = v
		}
		run()
		if i < 2 && len(m.fail.Events) > 0 {
			t.Fatal("premature")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if writes != 1 || calls != 5 || len(m.fail.Events) != 1 || m.fail.Events[0].State != "switched" || m.fail.Events[0].After != 380 {
		t.Fatalf("calls=%d writes=%d events=%v", calls, writes, m.fail.Events)
	}
}

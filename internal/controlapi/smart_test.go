package controlapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestSmartModes(t *testing.T) {
	for _, tc := range []struct {
		mode                string
		rollback, intervene bool
		writes              []string
	}{{"monitor", false, false, nil}, {"managed", false, false, []string{"B"}}, {"managed", true, false, []string{"B", "A"}}, {"managed", false, true, nil}} {
		name := "常用代理"
		reg := "JP 日本"
		child := mihomo.AISelector(name, reg)
		selected, parent := "A", child
		if tc.mode == "monitor" {
			parent = reg
		}
		var mu sync.Mutex
		var writes []string
		groups := func(context.Context, config.Config) ([]mihomo.ProxyGroup, error) {
			mu.Lock()
			defer mu.Unlock()
			return []mihomo.ProxyGroup{{Name: name, Type: "Selector", Selected: parent, Options: []string{reg, child}}, {Name: child, Type: "Selector", Selected: selected, SelectedProbeID: selected, Options: []string{reg, "A", "B"}, OptionProbeIDs: []string{"", "A", "B"}}, {Name: reg, Type: "URLTest", Selected: "A", SelectedProbeID: "A", Options: []string{"A", "B"}, OptionProbeIDs: []string{"A", "B"}}}, nil
		}
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			var v struct{ Name string }
			if json.NewDecoder(r.Body).Decode(&v) != nil {
				t.Error("invalid payload")
			}
			switch {
			case r.Method == "POST" && r.URL.Path == "/proxies/"+child+"/ai-probe":
				code := 200
				if v.Name == "A" || tc.rollback && selected == "B" {
					code = -1
				}
				if v.Name == "B" && tc.intervene {
					parent = "DIRECT"
				}
				fmt.Fprintf(w, `{"code":%d,"ms":210}`, code)
			case r.Method == "PUT" && r.URL.Path == "/proxies/"+child:
				selected = v.Name
				writes = append(writes, v.Name)
				w.WriteHeader(204)
			default:
				t.Error("unexpected write or path")
				w.WriteHeader(400)
			}
		}))
		dir := t.TempDir()
		s := Server{smart: newSmartCenter(dir), aiHealth: newAIMonitor(dir), fetchProxyGroups: groups}
		s.smart.tick = 1
		cfg := config.Default()
		cfg.Mihomo.APIAddr = api.URL
		gs, _ := groups(context.Background(), cfg)
		by := aiGroups(gs)
		p := smartConfig{Mode: tc.mode, Region: reg}
		r, ok := smartRoute(by, name, p)
		if !ok {
			t.Fatal("compatible selector rejected")
		}
		nodes := []mihomo.ProxyHealth{{Name: "A", Provider: "lab", ProbeID: "A", DelayMS: 70, Status: "reachable"}, {Name: "B", Provider: "lab", ProbeID: "B", DelayMS: 60, Status: "reachable"}}
		for i := 0; i < 3; i++ {
			s.smartCheck(context.Background(), cfg, p, r, by, nodes, time.Now().Add(time.Duration(i)*time.Minute))
		}
		api.Close()
		if !slices.Equal(writes, tc.writes) {
			t.Fatal(tc, writes)
		}
		if len(writes) > 0 {
			got := newSmartCenter(dir)
			if len(got.fail.Events) != 1 || got.fail.available(r, time.Now().Unix()) {
				t.Fatal("lost cooldown")
			}
		}
		if tc.intervene {
			gs, _ = groups(context.Background(), cfg)
			if _, ok := smartRoute(aiGroups(gs), name, p); ok {
				t.Fatal("manual override ignored")
			}
		}
	}
}

func TestSmartMediaQuotaAndScoring(t *testing.T) {
	dir := t.TempDir()
	s := Server{smart: newSmartCenter(dir), usage: newUsageBook(dir)}
	ctx := context.Background()
	cfg := config.Default()
	now := time.Now()
	at := now.Unix()
	g := mihomo.MediaGroup
	sel := mihomo.AISelector(g, "自动选择")
	r := aiRoute{service: g, selector: sel}
	n := mihomo.ProxyHealth{Name: "A", ProbeID: "a", Provider: "lab"}
	var mu sync.Mutex
	calls := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var v struct{ Target string }
		if json.NewDecoder(r.Body).Decode(&v) != nil || v.Target != "speed256" || r.Method != "POST" || r.URL.Path != "/proxies/"+sel+"/ai-probe" {
			t.Errorf("invalid sample target=%q path=%q want=%q", v.Target, r.URL.Path, "/proxies/"+sel+"/ai-probe")
		}
		calls++
		fmt.Fprint(w, `{"code":200,"speed":4194304}`)
	}))
	defer api.Close()
	cfg.Mihomo.APIAddr = api.URL
	s.measureMedia(ctx, cfg, r, n, []mihomo.ProxyHealth{{Name: "B", Provider: "lab", ProbeID: "b"}}, at)
	s.smart.save()
	s.smart = newSmartCenter(dir)
	s.measureMedia(ctx, cfg, r, n, nil, at+3599)
	mu.Lock()
	defer mu.Unlock()
	if calls != 2 {
		t.Fatal(calls)
	}
	for i := 0; i < 3; i++ {
		s.usage.captureMedia(ObservedConnection{Connection: mihomo.Connection{Chains: []string{"A", sel, g}, ProviderChains: []string{"lab", "", ""}}}, 10<<20, at-10+int64(i)*5, 5)
	}
	s.smart.trend.add(dayOf(now).Unix(), g, n, true, 200)
	q := s.smartQuality(r, n, now)
	if q.Samples != 3 || q.Observed != 2<<20 || q.Score != 99 {
		t.Fatal(q)
	}
	if s.mediaQuality("Netflix", n, at).Observed != 0 {
		t.Fatal("group leak")
	}
}

func TestGeminiPublicProbe(t *testing.T) {
	for _, v := range []struct {
		code   int
		status string
	}{{200, "ok"}, {400, "unknown"}, {401, "denied"}, {403, "denied"}, {429, "limited"}, {503, "server_error"}} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"code":%d,"ms":200}`, v.code) }))
		cfg := config.Default()
		cfg.Mihomo.APIAddr = api.URL
		got, _ := smartProbe(context.Background(), cfg, aiRoute{selector: mihomo.AISelector("AI", "自动选择")}, mihomo.ProxyHealth{Name: "A", Provider: "lab"}, "gemini")
		api.Close()
		if got != v.status {
			t.Fatalf("%d: %s", v.code, got)
		}
	}
}

func TestGithubComparison(t *testing.T) {
	for _, tc := range []struct {
		code         int
		limited      bool
		backup       int
		want, reason string
	}{{200, false, 0, "ok", ""}, {403, true, 200, "ok", "limited"}, {403, false, -1, "denied", "denied"}, {429, false, 403, "denied", "limited"}, {-1, false, -1, "connection_error", "connection_error"}} {
		var targets []string
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Target string }
			json.NewDecoder(r.Body).Decode(&req)
			targets = append(targets, req.Target)
			if req.Target == "github" {
				fmt.Fprintf(w, `{"code":%d,"limited":%t,"ms":150}`, tc.code, tc.limited)
			} else {
				fmt.Fprintf(w, `{"code":%d,"ms":400}`, tc.backup)
			}
		}))
		cfg := config.Default()
		cfg.Mihomo.APIAddr = api.URL
		route := aiRoute{selector: mihomo.AISelector("常用代理", "自动选择")}
		n := mihomo.ProxyHealth{Name: "A", Provider: "lab"}
		target, state, ms, reason := primaryProbe(context.Background(), cfg, route, n, "github")
		n.Name = "B"
		smartProbe(context.Background(), cfg, route, n, target)
		api.Close()
		want := []string{"github", "github"}
		if tc.reason != "" {
			want = []string{"github", "github-static", "github-static"}
		}
		if !slices.Equal(targets, want) || reason != tc.reason || state != tc.want || state == "ok" && tc.reason != "" && ms != 400 {
			t.Fatal(targets, state, ms, reason)
		}
	}
	dir := t.TempDir()
	b := newDecisionBook(dir)
	now := time.Now().Unix()
	b.log("test", &selectionDecision{At: now - 86400})
	d := &selectionDecision{At: now, Baseline: 245}
	x := d.candidate("A", "lab")
	x.MS = 168
	x.explain(245, false, 0)
	b.log("test", d)
	rows := newDecisionBook(dir).history("test")
	if len(rows) != 1 || !slices.Equal(rows[0].Candidates[0].Reasons, []string{"fast", "gain"}) {
		t.Fatal(rows)
	}
}

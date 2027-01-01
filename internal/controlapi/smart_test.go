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

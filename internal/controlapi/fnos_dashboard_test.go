package controlapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

func TestNASRouteEvidence(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rules/preview" || r.Method != "POST" {
			t.Error("unexpected request")
			w.WriteHeader(404)
			return
		}
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		if in["host"] != "api.example.org" {
			t.Error(in)
		}
		fmt.Fprint(w, `{"position":7,"kind":"RuleSet","payload":"openai","policy":"GPT"}`)
	}))
	defer core.Close()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Mihomo.APIAddr = core.URL
	s := Server{aiHealth: newAIMonitor(dir), configPath: filepath.Join(dir, "config.yaml")}
	if err := os.WriteFile(s.configPath, []byte(config.Render(cfg)), 0600); err != nil {
		t.Fatal(err)
	}
	s.fetchProxyGroups = func(context.Context, config.Config) ([]mihomo.ProxyGroup, error) {
		return []mihomo.ProxyGroup{{Name: "GPT", Selected: "JP"}, {Name: "JP", Selected: "edge", SelectedProbeID: "p"}}, nil
	}
	s.fetchProxyHealth = func(context.Context, config.Config) (mihomo.ProxyHealthSnapshot, error) {
		return mihomo.ProxyHealthSnapshot{Proxies: []mihomo.ProxyHealth{{Name: "edge", Provider: "A", ProbeID: "p", DelayMS: 40}, {Name: "edge", Provider: "B", ProbeID: "q"}}}, nil
	}
	s.aiHealth.quality.Ranks = map[string][]qualityRank{"GPT": {{ID: "p", Score: 81}}}
	s.fetchConnections = func(context.Context, config.Config) (mihomo.ConnectionsSnapshot, error) {
		return mihomo.ConnectionsSnapshot{Connections: []mihomo.Connection{{Metadata: map[string]any{"host": "api.example.org", "sourceIP": "private"}, Chains: []string{"edge", "previous"}}, {Metadata: map[string]any{"host": "other.example.org"}, Chains: []string{"secret"}}}}, nil
	}
	for _, domain := range []string{"https://example.org/a", "127.0.0.1", "foo:443", "abc..org", "evil-.com", "user@evil.net", "API.example.ORG."} {
		w := httptest.NewRecorder()
		s.handleRouteLookup(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"host":"`+domain+`"}`)))
		if domain != "API.example.ORG." {
			if w.Code != 422 {
				t.Fatal(domain, w.Code)
			}
			continue
		}
		var out struct {
			Predicted pathEvidence
			Observed  []pathEvidence
		}
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || w.Code != 200 || len(out.Observed) != 1 || out.Predicted.Provider != "A" || out.Predicted.Score == nil || *out.Predicted.Score != 81 || out.Observed[0].Provider != "" || strings.Join(out.Observed[0].Chain, "/") != "previous/edge" || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "secret") {
			t.Fatal(w.Body.String())
		}
	}
}

func TestNASStats(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cpu.stat")
	if cgroupCounter(p, "usage_usec") != nil {
		t.Fatal("missing data")
	}
	os.WriteFile(p, []byte("usage_usec 123\nuser_usec 100\n"), 0600)
	if n := cgroupCounter(p, "usage_usec"); n == nil || *n != 123 {
		t.Fatal(n)
	}
}

func TestDashboardDailyBlocks(t *testing.T) {
	dir := t.TempDir()
	s := Server{store: NewStore(dir), configPath: filepath.Join(dir, "config.yaml")}
	cfg := config.Default()
	cfg.Mihomo.APIAddr = "http://127.0.0.1:0"
	if err := os.WriteFile(s.configPath, []byte(config.Render(cfg)), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	days := map[string]int{now.Format("2006-01-02"): 17, now.AddDate(0, 0, -1).Format("2006-01-02"): 31}
	data, _ := json.Marshal(map[string]any{"days": days, "recent": []string{"private"}})
	if err := os.WriteFile(s.adPath("ad-history.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.handleDashboard(w, httptest.NewRequest("GET", "/", nil))
	var out map[string]any
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || out["blocked_today"] != float64(17) || strings.Contains(w.Body.String(), "private") {
		t.Fatal(w.Body.String())
	}
}

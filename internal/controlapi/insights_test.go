package controlapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"open-mihomo-gateway/internal/mihomo"
	"os"
	"testing"
	"time"
)

func TestUsageHistory(t *testing.T) {
	dir := t.TempDir()
	u := newUsageBook(dir)
	start := time.Now().Add(-90 * time.Second)
	x := ConnectionsResponse{counter: volume{100, 300}, Connections: []ObservedConnection{{Connection: mihomo.Connection{ID: "abc", Upload: 90, Download: 210, Chains: []string{"node", "selector"}, ProviderChains: []string{"provider1", ""}, Metadata: map[string]any{"host": "private.example"}}, OwnerKey: "device:a"}}}
	x.SampledAt = start
	x.Devices = []DeviceTraffic{{Key: "device:a", Name: "A", Online: true, ActiveConnections: 1}}
	if u.sample(x) != 0 {
		t.Fatal("baseline")
	}
	x.Devices = append(x.Devices, DeviceTraffic{Key: "ip:1", Name: "B", Online: true, ActiveConnections: 1})
	x.SampledAt = start.Add(5 * time.Second)
	x.counter = volume{120, 480}
	x.Connections[0].Upload += 10
	x.Connections[0].Download += 30
	if u.sample(x) != 0 {
		t.Fatal("one hit")
	}
	x.SampledAt = start.Add(10 * time.Second)
	if u.sample(x) != 1 || u.sample(x) != 0 {
		t.Fatal("new device")
	}
	x.counter = volume{1, 2}
	x.SampledAt = start.Add(15 * time.Second)
	if u.sample(x) != 0 {
		t.Fatal("reset")
	}
	u.flush(time.Now())
	raw, _ := os.ReadFile(u.path)
	if bytes.Contains(raw, []byte("private.example")) {
		t.Fatal("host persisted")
	}
	s := Server{usage: newUsageBook(dir)}
	r := httptest.NewRecorder()
	s.handleUsage(r, httptest.NewRequest("GET", "/api/v1/usage?span=7d", nil))
	var a struct {
		Usage  usageBucket
		Points []usageBucket
	}
	if json.Unmarshal(r.Body.Bytes(), &a) != nil || len(a.Points) != 7 || a.Usage.Total != (volume{20, 180}) || a.Usage.Routes["provider:provider1"] != (volume{10, 30}) || a.Usage.Devices[unclassifiedOwner] != (volume{10, 150}) {
		t.Fatalf("mismatch %+v", a)
	}
	if routeOf(ObservedConnection{Connection: mihomo.Connection{Chains: []string{"DIRECT"}}}) != "direct" {
		t.Fatal("direct")
	}
	x.SampledAt = time.Now()
	if s.usage.sample(x) != 0 {
		t.Fatal("restart alert")
	}
}
func TestCompareWindows(t *testing.T) {
	var h aiInsights
	k := aiPair{target: "api", candidate: "b"}
	now := time.Now().Unix()
	for i := 0; i < 3; i++ {
		if h.better(k, now+600*int64(i), 1000, 600, true) != (i == 2) {
			t.Fatal(i)
		}
	}
	for _, x := range [][2]int64{{799, 100}, {1000, 601}, {1000, 0}} {
		if h.better(k, now+1800, x[0], x[1], true) {
			t.Fatal(x)
		}
	}
	if h.better(k, now+2400, 1000, 200, true) || h.better(k, now+2401, 1000, 200, true) || h.better(k, now+3000, 1000, 200, true) || h.better(k, now+4100, 1000, 200, true) {
		t.Fatal("missing or duplicate sample")
	}
	dir := t.TempDir()
	m := newAIMonitor(dir)
	p := mihomo.ProxyHealth{Name: "x", Provider: "one", ProbeID: "p1"}
	sample := aiSample{ID: "openai", Chain: []string{"GPT", "x"}, Provider: "one", First: 400, Status: "auth_required"}
	m.observeAI([]aiSample{sample}, []mihomo.ProxyHealth{p}, time.Now())
	sample.Manual = true
	m.observeAI([]aiSample{sample}, []mihomo.ProxyHealth{p}, time.Now())
	m = newAIMonitor(dir)
	if len(m.insights.Days) != 1 || m.insights.Days[0].Samples != 1 || m.insights.Days[0].Sum != 400 || len(m.insights.summary(time.Now().AddDate(0, 0, 30))) != 0 {
		t.Fatal("persistence")
	}
}

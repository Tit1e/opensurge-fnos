package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

func TestAISlowAndCandidateEvidence(t *testing.T) {
	m := newAIMonitor(t.TempDir())
	r := aiRoute{service: "GPT", selector: mihomo.AISelector("GPT", "JP 日本"), leaf: "A"}
	x := aiSample{Status: "ok", Chain: []string{"GPT", r.selector, "A"}}
	for i, ms := range []int64{3100, 3100, 3000, 3300, 3500, 4000} {
		x.At += 60
		x.First = ms
		if m.fail.ready(r, aiTargets[0], x) != (i == 5) {
			t.Fatal(i)
		}
	}
	for _, last := range []int{0, 2310, 2311, 3100} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			calls++
			ms := 1000
			if calls == 2 {
				ms = last
			}
			fmt.Fprintf(w, `{"code":200,"ms":%d}`, ms)
		}))
		cfg := config.Default()
		cfg.Mihomo.APIAddr = server.URL
		_, ok := testAlternative(t.Context(), cfg, r, aiTargets[0], mihomo.ProxyHealth{Provider: "test", Name: "B"}, 3300)
		server.Close()
		if calls != 2 || ok != (last == 2310) {
			t.Fatal(last, calls, ok)
		}
	}
}
func TestQualityIsolationAndHistory(t *testing.T) {
	dir := t.TempDir()
	m := newAIMonitor(dir)
	now := time.Now().Unix()
	node := mihomo.ProxyHealth{Name: "JP [倍率:2.5]", Provider: "A", ProbeID: "p", Status: "unreachable", Probeable: true}
	nodes := []mihomo.ProxyHealth{node}
	for i := 0; i < 3; i++ {
		nodes[0].TestedAt = time.Unix(now+int64(i)*60, 0).Format(time.RFC3339)
		m.updateQuality(nodes, now+int64(i)*60)
	}
	if m.quality.Nodes["p"].Until != now+720 {
		t.Fatal("no isolation")
	}
	m = newAIMonitor(dir)
	nodes[0].Status = "reachable"
	nodes[0].DelayMS = 80
	for _, i := range []int64{700, 700, 730} {
		nodes[0].TestedAt = time.Unix(now+i, 0).Format(time.RFC3339)
		m.updateQuality(nodes, now+i)
	}
	row := m.quality.lookup("GPT", "p")
	if row.Count != 5 || row.OK != 2 || row.Until != 0 || row.Rate != 2.5 {
		t.Fatalf("%+v", row)
	}
	old := aiSample{ID: "openai", At: now - 6*86400, Status: "ok", HTTP: 200}
	m.record([]aiSample{old}, now)
	m = newAIMonitor(dir)
	report := m.reports("openai", now)[1]
	if report.Count != 0 || report.Daily[0].OK != 1 {
		t.Fatal("week lost")
	}
	m.history = []aiSample{{ID: "openai", At: now, Status: "timeout", Provider: "A", Chain: []string{"GPT", node.Name}}}
	m.updateQuality(nodes, now+730)
	if m.quality.lookup("GPT", "p").Score >= m.quality.lookup("Claude", "p").Score {
		t.Fatal("scores not service scoped")
	}
}
func TestConfigSnapshotRestoreAndCorruption(t *testing.T) {
	s := newTestServer(t)
	old, err := s.captureCopy()
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.saveCopy(old, "")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.readCopy(id)
	if err != nil {
		t.Fatal(err)
	}
	if err = writeAtomic(s.copyPaths()[1], []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	current, err := s.captureCopy()
	if err != nil {
		t.Fatal(err)
	}
	deps := profileApplyDeps{stateExists: func(config.Config) (bool, error) { return false, nil }, validate: func(config.Config) error { return errors.New("invalid") }}
	if s.restoreCopy(context.Background(), target, current, deps) == nil {
		t.Fatal("ignored validation")
	}
	again, _ := s.captureCopy()
	if string(again.Overlay) != "changed" {
		t.Fatal("rollback lost overlay")
	}
	deps.validate = func(config.Config) error { return nil }
	if err = s.restoreCopy(t.Context(), target, current, deps); err != nil {
		t.Fatal(err)
	}
	again, _ = s.captureCopy()
	data, _ := json.Marshal(again)
	if copyDigest(data) != id {
		t.Fatal("not restored")
	}
	if err = os.WriteFile(filepath.Join(s.historyDir(), id+".json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{id, "../bad"} {
		if _, err = s.readCopy(bad); err == nil {
			t.Fatal("invalid backup accepted")
		}
	}
	if err = writeAtomic(filepath.Join(s.historyDir(), "keep.json"), []byte("2"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		current.DNS = []byte(fmt.Sprint(i))
		if _, err = s.saveCopy(current, ""); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.listCopies()
	if err != nil || len(l) != 3 {
		t.Fatal("retention should keep two valid plus corrupt", l, err)
	}
}

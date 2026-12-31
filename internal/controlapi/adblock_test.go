package controlapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"open-mihomo-gateway/internal/config"
)

func TestAdSettingsHistory(t *testing.T) {
	s := newTestServer(t)
	a, rev, err := s.loadAds()
	if err != nil || !a.Enabled || a.Sources[0] != baseAds {
		t.Fatal(a, err)
	}
	put := func(expected int) {
		b, _ := json.Marshal(a)
		r := httptest.NewRequest("PUT", "/api/v1/adblock", bytes.NewReader(b))
		r.Header.Set("If-Match", `"`+rev+`"`)
		w := httptest.NewRecorder()
		s.handleAds(w, r)
		if w.Code != expected {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	a.Entries = []adEntry{{Domain: "https://example.org"}}
	put(400)
	a.Entries[0].Domain = "Ad.Example.org."
	put(200)
	put(409)
	saved, err := s.captureCopy()
	if err != nil || !bytes.Contains(saved.Ads, []byte("ad.example.org")) {
		t.Fatal(err)
	}
	id, err := s.saveCopy(saved, "")
	if err != nil {
		t.Fatal(err)
	}
	old := saved
	old.Ads = nil
	if err = s.writeCopy(old); err != nil {
		t.Fatal(err)
	}
	restored, err := s.readCopy(id)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.writeCopy(restored); err != nil {
		t.Fatal(err)
	}
	v, _, err := s.loadAds()
	if err != nil || v.Entries[0].Domain != "ad.example.org" {
		t.Fatal(v, err)
	}
}
func TestAdSources(t *testing.T) {
	cfg := config.Default()
	cfg.Gateway.LANIP = "192.168.1.10"
	cfg.Gateway.LANPrefixLen = 24
	a := adSettings{Sources: []string{"custom-feed"}, Feed: "owner/repo/main/list.txt", Devices: map[string]string{"192.168.1.2": "on"}, Entries: []adEntry{}}
	if !a.valid(cfg) {
		t.Fatal(a)
	}
	for _, f := range []string{"https://localhost/list.txt", "a/b/c/../a.txt", "a/b/c/d.txt?secret", "a/b/c/a.yaml", ""} {
		a.Feed = f
		if a.valid(cfg) {
			t.Fatal(f)
		}
	}
	a.Sources = []string{baseAds}
	a.Devices["192.168.2.1"] = "off"
	if a.valid(cfg) {
		t.Fatal("wrong LAN")
	}
	for _, raw := range []string{"", "<html>", "192.168.1.2", "example.org\n*.local"} {
		if _, _, err := normalizeAds([]byte(raw), 1, 0); err == nil {
			t.Fatal(raw)
		}
	}
	data, n, err := normalizeAds([]byte("# example\n+.Test.org\nTEST.org\n"), 1, 0)
	if err != nil || n != 1 || string(data) != "test.org" {
		t.Fatal(n, err)
	}
	if _, _, err = normalizeAds([]byte(strings.Repeat("a.org\n", 10)), 1, 10); err == nil {
		t.Fatal("abnormal drop")
	}
}

// 手动或定时检查真实上游，不将第三方规则打包进仓库或 Release。
func TestAdFeedCompatibility(t *testing.T) {
	if os.Getenv("OPENSURGE_CHECK_AD_FEEDS") != "1" {
		t.Skip("opt-in network test")
	}
	s := &Server{store: NewStore(t.TempDir())}
	for id := range adFeeds {
		t.Run(id, func(t *testing.T) {
			n, err := s.fetchAds(t.Context(), id, "", 0)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(s.adPath(id + ".domains"))
			if err != nil || !bytes.Contains(b, []byte("\ndoubleclick.net\n")) {
				t.Fatal("expected test domain missing")
			}
			t.Logf("%d unique domains, sha256 %s", n, copyDigest(b))
		})
	}
}

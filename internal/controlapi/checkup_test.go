package controlapi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"open-mihomo-gateway/internal/mihomo"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeliveryBoundaries(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "delivery.json")
	if _, state := loadDelivery(dir); state != "disabled" {
		t.Fatal(state)
	}
	token := strings.Repeat("a", 48)
	d := deliveryConfig{"example.org", map[string]string{"mac": token, "iphone": strings.Repeat("b", 48)}}
	data, _ := json.Marshal(d)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, state := loadDelivery(dir); state != "ok" {
		t.Fatal(state)
	}
	os.Chmod(file, 0644)
	if _, state := loadDelivery(dir); state != "invalid_config" {
		t.Fatal(state)
	}
	os.Chmod(file, 0600)
	os.Rename(file, file+".real")
	os.Symlink(file+".real", file)
	if _, state := loadDelivery(dir); state != "invalid_config" {
		t.Fatal(state)
	}
	raw := "http://127.0.0.1:38324/share/sub/source?token=" + token + "&target=ClashMeta&noFlow=true&v=3"
	for i, link := range []string{raw, raw + "&token=" + token, raw + "&other=1", strings.Replace(raw, "127.0.0.1", "localhost", 1), strings.Replace(raw, "source", "qsm", 1)} {
		links := localLinks([]byte("proxy-providers:\n  stash:\n    url: " + link))
		if (len(links) == 1) != (i == 0) {
			t.Fatal(i)
		}
	}
	for _, body := range []string{"<html>", "proxies: []", "proxies: [{name: a, type: ss, server: host, port: 65536}]"} {
		v := downloadResult{checkItem: checkItem{State: "ok"}, data: []byte(body)}
		v.nodes()
		if v.State != "bad_body" {
			t.Fatal(v.State)
		}
	}
}
func TestDeliveryChain(t *testing.T) {
	c := newCheckClient()
	var live, requests atomic.Int32
	mac := strings.Repeat("a", 48)
	phone := strings.Repeat("b", 48)
	d := deliveryConfig{"example.org", map[string]string{"mac": mac, "iphone": phone}}
	c.client.Transport = barkTransport(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if live.Add(1) > 3 {
			t.Error("excess concurrency")
		}
		defer live.Add(-1)
		time.Sleep(time.Millisecond)
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.UserAgent() != "Stash/3.0" {
			t.Error("request")
		}
		body := "proxies: [{name: secret, type: ss, server: host, port: 443}]"
		code := 200
		switch {
		case r.URL.Path == "/ready":
			body = `{"readyConnections":0}`
		case strings.HasSuffix(r.URL.Path, "config-all.yaml"):
			prefix := "https://example.org/v1/" + phone + "/"
			body = "rules: [MATCH]\nproxy-providers:\n  stash: {url: " + prefix + "stash.yaml}\n  qsm: {url: " + prefix + "qsm.yaml}"
		case strings.Contains(r.URL.Path, mac+"/stash"):
			body = strings.Replace(body, "443", "444", 1)
		case strings.Contains(r.URL.Path, phone+"/qsm"):
			code = 302
		case r.URL.Path == "/large":
			body = strings.Repeat("a", (2<<20)+1)
		}
		return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://example.invalid/"}}, Body: io.NopCloser(strings.NewReader(body)), TLS: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{NotAfter: time.Now().Add(time.Hour)}}}}, nil
	})
	rows := c.delivery(t.Context(), d, map[string]string{"stash": "http://localhost/source", "qsm": "http://localhost/qsm"}, true, true)
	states := map[string]string{}
	for _, x := range rows {
		states[x.ID] = x.State
	}
	if requests.Load() != 9 {
		t.Fatal(requests.Load())
	}
	for id, want := range map[string]string{"tunnel": "disconnected", "certificate": "expiring", "mac.config": "bad_config", "iphone.config": "ok", "mac.compare.stash": "different", "iphone.compare.stash": "ok", "iphone.qsm": "http_error", "iphone.compare.qsm": "unknown"} {
		if states[id] != want {
			t.Fatal(id, states)
		}
	}
	b, _ := json.Marshal(rows)
	for _, private := range []string{phone, mac, "secret", "example.org"} {
		if strings.Contains(string(b), private) {
			t.Fatal("leak")
		}
	}
	if c.read(context.Background(), "test", "https://example.org/large").State != "bad_body" {
		t.Fatal("size")
	}
}
func TestDeliveryEpisode(t *testing.T) {
	w := deliveryWatch{}
	for i, state := range []string{"disconnected", "disconnected", "disconnected", "disconnected", "ok", "unknown", "ok", "ok"} {
		msg := w.observe([]checkItem{{ID: "tunnel", State: state}, {ID: "mac.config", State: state}})
		if (msg != "") != (i == 2 || i == 7) {
			t.Fatal(i, msg)
		}
	}
	if w.retry() {
		t.Fatal("recovered")
	}
}
func TestCheckupReadAndCooldown(t *testing.T) {
	s := Server{store: NewStore(t.TempDir()), configPath: filepath.Join(t.TempDir(), "missing")}
	for i, method := range []string{"GET", "POST", "POST", "GET"} {
		w := httptest.NewRecorder()
		s.handleCheckup(w, httptest.NewRequest(method, "/", nil))
		if w.Code != []int{200, 200, 429, 200}[i] || strings.Contains(w.Body.String(), "invalid_config") != (i == 1 || i == 3) {
			t.Fatal(i, w.Code, w.Body.String())
		}
	}
}
func TestCheckupEvidence(t *testing.T) {
	target := ConnectivityTarget{ID: "google", ExpectedRoute: "proxy"}
	for i, chain := range [][]string{nil, {"DIRECT"}, {"node"}} {
		if siteCheck(target, aiSample{HTTP: 204, Chain: chain}).State != []string{"unconfirmed", "mismatch", "ok"}[i] {
			t.Fatal(i)
		}
	}
	data := []byte("rules:\n  - DOMAIN,x,DIRECT\n  - RULE-SET,global-adblock,REJECT")
	snap := mihomo.ProvidersSnapshot{RuleProviders: []mihomo.RuleProvider{{Name: "global-adblock", RuleCount: 2}}}
	if ruleCheck(data, snap, 0).State != "ok" || ruleCheck(data, mihomo.ProvidersSnapshot{}, 0).State != "missing" {
		t.Fatal("rules")
	}
}

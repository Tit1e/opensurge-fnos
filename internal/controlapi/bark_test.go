package controlapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"open-mihomo-gateway/internal/gateway"
	"open-mihomo-gateway/internal/mihomo"
)

type barkTransport func(*http.Request) (*http.Response, error)

func (f barkTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const fixtureKey = "exampleOnlyTestKey1234"

func pairedBark(t *testing.T) *barkNotifier {
	t.Helper()
	b := newBark(t.TempDir())
	if err := os.WriteFile(filepath.Join(b.dir, "bark-device-key"), []byte(fixtureKey), 0600); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBarkSettingsAndTest(t *testing.T) {
	b := pairedBark(t)
	s := Server{bark: b}
	request := func(method, body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.handleBark(rec, httptest.NewRequest(method, "/api/v1/bark", strings.NewReader(body)))
		if rec.Code != want || strings.Contains(rec.Body.String(), fixtureKey) {
			t.Fatalf("unexpected response %d", rec.Code)
		}
	}
	request("GET", "", 200)
	request("POST", "", 409)
	request("PUT", `{"enabled":true,"key":"replacement"}`, 400)
	request("PUT", `{"enabled":true,"subscriptions":true}`, 200)
	if !newBark(b.dir).settings.Enabled {
		t.Fatal("lost settings")
	}
	request("POST", "", 200)
	request("POST", "", 429)
	b.notify("ai", "not allowed")
	if len(b.queue) != 1 {
		t.Fatal("category filter")
	}
	request("PUT", `{"enabled":false}`, 200)
	e := <-b.queue
	b.deliver(t.Context(), e)
	if e.Status != "cancelled" {
		t.Fatal(e.Status)
	}
	if err := os.Chmod(filepath.Join(b.dir, "bark-device-key"), 0644); err != nil {
		t.Fatal(err)
	}
	request("PUT", `{"enabled":true}`, 409)
}

func TestBarkDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := pairedBark(t)
		b.settings.Enabled = true
		attempts := 0
		b.client.Transport = barkTransport(func(r *http.Request) (*http.Response, error) {
			attempts++
			var payload map[string]string
			if r.URL.String() != "https://api.day.app/push" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&payload) != nil || payload["device_key"] != fixtureKey || strings.Contains(payload["body"], "private") || !strings.Contains(payload["body"], "GPT") {
				t.Fatal("wrong endpoint, credential or body")
			}
			code := 503
			if attempts >= 3 {
				code = 200
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"code":200}`))}, nil
		})
		b.aiResult(aiSwitch{Service: "GPT", State: "switched", From: "private", To: "private"})
		e := <-b.queue
		start := time.Now()
		b.deliver(t.Context(), e)
		if e.Status != "accepted" || attempts != 3 || time.Since(start) != 40*time.Second {
			t.Fatal(e.Status, attempts)
		}
		b.client.Transport = barkTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":400}`))}, nil
		})
		if ok, retry := b.send(t.Context(), "test"); ok || retry {
			t.Fatal("accepted invalid response")
		}
	})
}

func TestBarkTransitions(t *testing.T) {
	b := pairedBark(t)
	b.settings.Enabled = true
	w := subscriptionWatch{}
	for _, bad := range []bool{true, true, false, true, true} {
		w.sample(b, "qsm", bad)
	}
	if len(b.queue) != 0 {
		t.Fatal("early warning")
	}
	for _, bad := range []bool{true, true, true, false, false, false} {
		w.sample(b, "qsm", bad)
	}
	if len(b.queue) != 2 {
		t.Fatal("expected one warning and one recovery")
	}
	now := time.Now()
	a := MihomoRecoveryStatus{State: "recovering", Reason: gateway.FaultFrontDNS, Attempts: 1, LastAttempt: &now}
	b.recoveryResult(a, a)
	b.recoveryResult(a, MihomoRecoveryStatus{State: "idle", Local: "paused"})
	if len(b.queue) != 2 {
		t.Fatal("stop treated as recovery")
	}
	b.recoveryResult(a, MihomoRecoveryStatus{State: "idle", Local: "healthy"})
	if len(b.queue) != 3 {
		t.Fatal("missing recovery")
	}
	for range 80 {
		b.notify("ai", "test")
	}
	if len(b.queue) != 32 || len(b.history) != 50 || b.history[0].Status != "failed" {
		t.Fatal("queue overflow")
	}
}

func TestBarkFreshness(t *testing.T) {
	data := []byte("proxy-providers:\n  stash: {type: http, interval: 600}\n  qsm: {type: http, interval: 600}\n")
	now := time.Now().Truncate(time.Second)
	for _, tc := range []struct {
		age   int
		count int
		bad   bool
	}{{1199, 50, false}, {1201, 50, true}, {0, 0, true}} {
		providers := mihomo.ProvidersSnapshot{ProxyProviders: []mihomo.ProxyProvider{{Name: "qsm", UpdatedAt: now.Add(-time.Duration(tc.age) * time.Second).Format(time.RFC3339Nano), ProxyCount: tc.count}}}
		got := providerFreshness(data, providers, now)
		if len(got) != 2 || !got["stash"] || got["qsm"] != tc.bad {
			t.Fatal(got)
		}
	}
}

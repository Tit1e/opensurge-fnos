package controlapi

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/gateway"
)

func TestAIStatus(t *testing.T) {
	for _, tc := range []struct {
		id         string
		code       int
		challenge  bool
		body, want string
	}{
		{"chatgpt", 200, false, "", "ok"}, {"chatgpt", 403, false, "unsupported_country_region_territory", "region"}, {"claude", 403, true, "", "challenge"}, {"claude", 403, false, "", "forbidden"}, {"anthropic", 401, false, "", "auth_required"}, {"openai", 401, false, "", "auth_required"}, {"chatgpt", 401, false, "", "unexpected"}, {"daily", 404, false, "", "edge_only"}, {"openai", 429, false, "", "limited"}, {"cloudcode", 502, false, "", "server_error"}, {"antigravity", 302, false, "", "redirect"},
	} {
		if got := aiStatus(tc.id, tc.code, tc.challenge, tc.body); got != tc.want {
			t.Errorf("%+v: got %s", tc, got)
		}
	}
}

func TestAIProbeThroughLocalProxy(t *testing.T) {
	var hits atomic.Int32
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != "GET" || r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request or credentials")
		}
		w.Header().Set("cf-mitigated", "challenge")
		w.WriteHeader(403)
		io.WriteString(w, "private page text")
	}))
	defer origin.Close()
	pool := x509.NewCertPool()
	pool.AddCert(origin.Certificate())
	var port atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "example.com:443" {
			t.Error("expected CONNECT")
			return
		}
		_, p, _ := net.SplitHostPort(r.RemoteAddr)
		port.Store(p)
		upstream, err := net.Dial("tcp", origin.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer upstream.Close()
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\n")
		go io.Copy(upstream, conn)
		io.Copy(conn, upstream)
	}))
	defer proxy.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/connections" {
			t.Error("probe must not change policy or measure delay")
		}
		fmt.Fprintf(w, `{"connections":[{"metadata":{"host":"example.com","sourceIP":"127.0.0.1","sourcePort":"1"},"chains":["wrong"]},{"metadata":{"host":"example.com","sourceIP":"127.0.0.1","sourcePort":"%s"},"chains":["server","JP","GPT"],"rule":"RuleSet"}]}`, port.Load())
	}))
	defer api.Close()
	cfg := config.Default()
	cfg.Mihomo.MixedPort = proxy.Listener.Addr().(*net.TCPAddr).Port
	cfg.Mihomo.APIAddr = api.URL
	cfg.Mihomo.Secret = "test-controller-only"
	target := aiTarget{"openai", "GPT", "example.com", "/v1/models"}
	x := probeAIWithRoots(context.Background(), cfg, target, pool)
	raw, _ := json.Marshal(x)
	if hits.Load() != 1 || x.Status != "challenge" || x.HTTP != 403 || x.TLS < 1 || x.First < 1 || x.Tunnel < 1 || !slices.Equal(x.Chain, []string{"GPT", "JP", "server"}) || strings.Contains(string(raw), "private") {
		t.Fatalf("result %s", raw)
	}
	if x := probeAIWithRoots(context.Background(), cfg, target, x509.NewCertPool()); x.Status != "tls_error" || !slices.Equal(x.Chain, []string{"GPT", "JP", "server"}) {
		t.Fatalf("untrusted TLS: %+v", x)
	}
}

func TestAIHealthHistoryAndSettings(t *testing.T) {
	base := newTestServer(t)
	s, err := New(Options{ConfigPath: base.configPath, Addr: "0.0.0.0:61767", BaseURL: "http://192.168.1.20:61767", StoreDir: t.TempDir(), Runner: fakeRunner{}})
	if err != nil {
		t.Fatal(err)
	}
	m := s.aiHealth
	if performAuthorized(s, "PUT", "/api/v1/ai-health/settings", []byte(`{"group":"Claude","enabled":false}`)).Code != 200 {
		t.Fatal("settings")
	}
	m.probe = func(_ context.Context, _ config.Config, target aiTarget) aiSample {
		return aiSample{At: time.Now().Unix(), ID: target.ID, HTTP: 200, Status: "ok"}
	}
	s.gatewayStatus = func(context.Context, config.Config) (gateway.Status, error) {
		return gateway.Status{Gateway: "stopped"}, nil
	}
	if s.checkAI(context.Background(), "") != "offline" || len(m.history) != 0 {
		t.Fatal("must not sample a stopped gateway")
	}
	s.gatewayStatus = func(context.Context, config.Config) (gateway.Status, error) {
		return gateway.Status{Gateway: "running", Mihomo: "running (v1.19)"}, nil
	}
	if s.checkAI(context.Background(), "https://private.invalid") != "no_targets" {
		t.Fatal("unexpected target accepted")
	}
	if r := performAuthorized(s, "POST", "/api/v1/ai-health/tests", []byte(`{}`)); r.Code != 200 || len(m.history) != 5 {
		t.Fatalf("%d: %s", r.Code, r.Body.String())
	}
	if s.checkAI(context.Background(), "") != "busy" {
		t.Fatal("missing cooldown")
	}
	m.last = time.Time{}
	if s.checkAI(context.Background(), "claude") != "" || len(m.history) != 6 {
		t.Fatal("single manual check")
	}
	now := time.Now().Unix()
	m.record([]aiSample{{At: now, ID: "chatgpt", Status: "timeout"}}, now)
	restored := newAIMonitor(s.store.Dir())
	r := restored.reports("chatgpt", now)
	if restored.enabled["Claude"] || len(r[0].History) != 2 || r[0].Reachable != 1 || r[0].Failures != 1 || len(r[1].History) != 0 || restored.reports("", now+86400)[0].Count != 0 {
		t.Fatalf("history %+v", r)
	}
	if err := os.WriteFile(filepath.Join(m.dir, "settings.json"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	restored = newAIMonitor(s.store.Dir())
	if restored.warning != "settings" || restored.enabled["GPT"] {
		t.Fatal("corrupt settings enabled probes")
	}
}

func TestAIHealthClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := time.Now()
		var times []time.Duration
		go runAISchedule(ctx, func() { times = append(times, time.Since(started)); time.Sleep(4 * time.Second) })
		time.Sleep(140 * time.Second)
		cancel()
		synctest.Wait()
		if !slices.Equal(times, []time.Duration{15 * time.Second, 75 * time.Second, 135 * time.Second}) {
			t.Fatalf("schedule: %v", times)
		}
	})
}

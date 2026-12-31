package controlapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNASDirectLAN(t *testing.T) {
	dir := t.TempDir()
	const host = "192.168.3.20:61767"
	const client = "192.168.3.30:50920"
	const prefs = "/api/v1/ui-preferences"
	const session = "/api/v1/auth/session"
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("gateway:\n  mode: same_lan\n  lan_ip: 192.168.3.20\n  lan_prefix_len: 24\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var token string
	open := func(cidr string) http.Handler {
		t.Helper()
		if cidr != "" {
			if err := os.WriteFile(filepath.Join(dir, "lan-passwordless.cidr"), []byte(cidr+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		s, err := New(Options{ConfigPath: cfg, StoreDir: filepath.Join(dir, "store"), Addr: "0.0.0.0:61767", BaseURL: "http://" + host, Runner: fakeRunner{}})
		if err != nil {
			t.Fatal(err)
		}
		token = s.token
		return s.Handler()
	}
	handler := open("")
	check := func(path, peer, authority, local, header, value string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if header == "Origin" {
			method = "PUT"
		}
		body := `{"language":"en"}`
		if path == "/api/v1/auth/password" {
			method = http.MethodPost
			body = `{"old_password":"wrong","password":"new test passphrase"}`
		}
		r := httptest.NewRequest(method, "http://"+authority+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.RemoteAddr = peer
		if local != "" {
			addr, err := net.ResolveTCPAddr("tcp", local)
			if err != nil {
				t.Fatal(err)
			}
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, addr))
		}
		if header != "" {
			r.Header.Set(header, value)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s %s %s %s: got %d want %d, cookies=%d", path, peer, authority, header, w.Code, want, len(w.Result().Cookies()))
		}
		return w
	}
	// 使用有效凭据，确保请求在路由层就被拒绝。
	for _, endpoint := range []string{
		"GET sleep-prevention", "PUT sleep-prevention", "GET recovery/card", "POST recovery",
		"POST recovery/prepare", "POST recovery/discard", "POST recovery/archive",
		"POST recovery/abandon-takeover", "POST recovery/router-restored", "POST recovery/manual-finish",
		"POST recovery/client-validated", "POST recovery/client-validation-skip", "POST recovery/keep-static",
		"POST network/apply-static", "POST network/dhcp-probe", "POST network/restore-dhcp",
	} {
		method, route, _ := strings.Cut(endpoint, " ")
		r := httptest.NewRequest(method, "http://"+host+"/api/v1/"+route, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s: unexpected status %d", endpoint, w.Code)
		}
	}
	check("/api/v1/adblock", client, host, host, "", "", 401)
	check("/api/v1/updates", client, host, host, "", "", 401)
	check("/api/v1/updates/download", client, host, host, "", "", 401)
	check("/api/v1/dashboard", client, host, host, "", "", 401)
	check("/api/v1/checkup", client, host, host, "", "", 401)
	check(prefs, client, host, host, "", "", 401)
	for _, bad := range []string{"invalid", "0.0.0.0/0", "192.168.0.0/16", "192.168.4.0/24", "192.168.3.1/24"} {
		handler = open(bad)
		check(prefs, client, host, host, "", "", 401)
	}
	handler = open("192.168.3.0/24")
	tsFile := filepath.Join(dir, "tailscale-host")
	for _, v := range []string{"100.64.0.0/10", "100.64.0.9,100.64.0.8", "example.org", "100.64.0.9"} {
		if err := os.WriteFile(tsFile, []byte(v+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		handler = open("")
		want := 403
		if v == "100.64.0.9" {
			want = 401
		}
		check(prefs, "100.64.0.2:1234", "100.64.0.9:61767", "100.64.0.9:61767", "", "", want)
		check(prefs, client, "100.64.0.9:61767", host, "", "", want)
		check(prefs, client, "100.64.0.8:61767", host, "", "", 403)
	}
	check("/api/v1/checkup", client, host, host, "", "", 200)
	for _, peer := range []string{client, "100.64.0.2:1234"} {
		w := check(session, peer, host, host, "", "", 200)
		var v struct {
			Authenticated bool
			Fnos          bool
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || !v.Fnos || v.Authenticated != (peer == client) {
			t.Fatalf("session: %s", w.Body.String())
		}
	}
	check(prefs, client, host, host, "", "", 200)
	check(prefs, client, host, host, "Origin", "http://"+host, 200)
	check(prefs, client, host, host, "Origin", "https://other.test", 403)
	check(prefs, "127.0.0.1:50000", host, host, "Authorization", "Bearer "+token, 200)
	check(prefs, "127.0.0.1:50000", host, host, "Authorization", "Bearer invalid", 401)
	wrong := check("/api/v1/auth/password", client, host, host, "Origin", "http://"+host, 400)
	if !strings.Contains(wrong.Body.String(), "password_incorrect") {
		t.Fatal("expected old credential check")
	}
	for _, peer := range []string{"bad", "127.0.0.1:1234", host, "100.64.0.2:1234", "203.0.113.7:1234", "192.168.4.2:1234", "192.168.3.255:1234", "[fd00::1]:1234"} {
		check(prefs, peer, host, host, "", "", 401)
	}
	check(prefs, client, "opensurge.test.fnos.net", host, "", "", 401)
	check(prefs, client, host, "", "", "", 401)
	check(prefs, client, host, "100.64.0.3:61767", "", "", 401)
	for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "Via", "Sec-Fetch-Site"} {
		check(prefs, client, host, host, h, "cross-site", 401)
	}
	handler = open("192.168.3.30/32")
	check(prefs, client, host, host, "", "", 200)
	check(prefs, "192.168.3.31:1234", host, host, "", "", 401)
}

package controlapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNASManagementSession(t *testing.T) {
	dir := t.TempDir()
	const base = "https://opensurge.test.fnos.net"
	options := Options{ConfigPath: filepath.Join(dir, "config.yaml"), StoreDir: filepath.Join(dir, "store"), Addr: "0.0.0.0:61767", BaseURL: "http://192.168.1.20:61767", Runner: fakeRunner{}}
	open := func() *Server {
		s, err := New(options)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	path := s.lan.initialPasswordPath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe initial file permissions")
	}
	initial := strings.TrimSpace(string(data))
	do := func(method, path, origin string, body map[string]string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, base+path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d, want %d", method, path, w.Code, want)
		}
		return w
	}
	login := func(value string, want int) *httptest.ResponseRecorder {
		return do("POST", "/api/v1/auth/login", base, map[string]string{"password": value}, nil, want)
	}
	do("GET", "/api/v1/overview", base, nil, nil, 401)
	do("POST", "/api/v1/auth/login", "http://192.168.1.20:61767", nil, nil, 403)
	login("incorrect management passphrase", 401)
	cookie := login(initial, 200).Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("missing secure cookie flags")
	}
	body := "proxies: []\nrules:\n  - MATCH,DIRECT\n"
	source, err := s.importReader("sample", "mihomo_profile", "file:sample.yaml", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	download := "/api/v1/sources/" + source.ID + "/download"
	do("GET", download, base, nil, nil, 401)
	if result := do("GET", download, base, nil, cookie, 200); result.Body.String() != body || !strings.HasPrefix(result.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("snapshot download changed")
	}
	next := randomToken(18)
	do("POST", "/api/v1/auth/password", base, map[string]string{"old_password": initial, "password": next}, cookie, 200)
	do("GET", "/api/v1/overview", base, nil, cookie, 401)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("initial credential still present")
	}
	s = open()
	login(initial, 401)
	login(next, 200)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("restart reset management credentials")
	}
}

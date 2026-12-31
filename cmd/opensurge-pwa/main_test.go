package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestGateway(t *testing.T) {
	const host = "nas.example.ts.net:8443"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Tailscale-User-Login") != "" || r.Header.Get("X-Forwarded-Proto") != "https" || r.Header.Get("X-Forwarded-For") != "" || !strings.HasPrefix(r.Host, "127.0.0.1:") {
			t.Error("unexpected forwarding")
		}
		if r.Method == "POST" {
			if r.Header.Get("Origin") != "https://"+r.Host || r.Header.Get("Cookie") != "session=test" {
				t.Error("invalid browser session forwarding")
			}
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `<html><head><meta name="viewport" content="width=device-width, initial-scale=1.0" /><link rel="apple-touch-icon" href="/opensurge-icon.png" /></head></html>`)
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	h := gateway(host, u)
	for _, tc := range []struct {
		method, authority, path, origin string
		status                          int
	}{
		{"GET", host, "/", "", 200}, {"GET", "bad.example", "/", "", 403}, {"GET", host, "/enter", "", 404}, {"GET", host, "/bootstrap?code=x", "", 404}, {"POST", host, "/api/v1/session/bootstrap", "https://" + host, 404}, {"POST", host, "/api/v1/test", "", 403}, {"POST", host, "/api/v1/test", "https://bad.example", 403}, {"POST", host, "/api/v1/test", "https://" + host, 401},
	} {
		r := httptest.NewRequest(tc.method, "https://"+tc.authority+tc.path, nil)
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		r.Header.Set("Cookie", "session=test")
		r.Header.Set("Authorization", "Bearer test")
		r.Header.Set("Tailscale-User-Login", "test")
		r.Header.Set("X-Forwarded-For", "192.168.1.2")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%+v got %d", tc, w.Code)
		}
		if (w.Code == 200 || w.Code == 401) && w.Header().Get("Cache-Control") != "no-store" {
			t.Error("cache policy")
		}
		if w.Code == 200 {
			for _, marker := range []string{`content="black-translucent"`, `viewport-fit=cover`, `env(safe-area-inset-top`, `html[data-theme="dark"]`, `html[data-theme="light"]`} {
				if !strings.Contains(w.Body.String(), marker) {
					t.Errorf("missing iOS status bar marker %s", marker)
				}
			}
		}
		if w.Code == 200 && (!strings.Contains(w.Body.String(), "/pwa.js") || strings.Count(w.Body.String(), "apple-touch-icon") != 1) {
			t.Error("missing PWA head")
		}
	}
	upstream.Close()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "https://"+host+"/", nil))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

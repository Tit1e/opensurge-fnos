// Tailscale Serve 的回环后端。只增强现有控制台，不持有管理令牌或读取 NAS 配置。
package main

import (
	"bytes"
	"embed"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

//go:embed static
var assets embed.FS

const head = `<link rel="manifest" href="/manifest.webmanifest">
<link rel="apple-touch-icon" sizes="180x180" href="/icon-180.png">
<meta name="theme-color" content="#0d1b17" media="(prefers-color-scheme: dark)">
<meta name="theme-color" content="#f2f7f4" media="(prefers-color-scheme: light)">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-title" content="OpenSurge">
<meta name="apple-mobile-web-app-status-bar-style" content="default">
<script defer src="/pwa.js"></script>`

func gateway(host string, backend *url.URL) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(backend)
			p.Out.Host = backend.Host
			p.Out.Header.Set("Accept-Encoding", "identity")
			p.Out.Header.Del("Authorization")
			for k := range p.Out.Header {
				if strings.HasPrefix(strings.ToLower(k), "tailscale-") {
					p.Out.Header.Del(k)
				}
			}
			p.Out.Header.Set("X-Forwarded-Proto", "https")
			if p.In.Header.Get("Origin") != "" {
				p.Out.Header.Set("Origin", "https://"+backend.Host)
			}
		},
		ModifyResponse: func(r *http.Response) error {
			r.Header.Set("Cache-Control", "no-store")
			if r.Request.Method != "GET" || r.StatusCode != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") || strings.HasPrefix(r.Request.URL.Path, "/api/") {
				return nil
			}
			defer r.Body.Close()
			b, err := io.ReadAll(io.LimitReader(r.Body, (1<<20)+1))
			if err != nil {
				return err
			}
			if len(b) > 1<<20 || !bytes.Contains(b, []byte("</head>")) {
				return fmt.Errorf("invalid app shell")
			}
			b = bytes.Replace(b, []byte(`<link rel="apple-touch-icon" href="/opensurge-icon.png" />`), nil, 1)
			b = bytes.Replace(b, []byte(`initial-scale=1.0"`), []byte(`initial-scale=1.0, viewport-fit=cover"`), 1)
			b = bytes.Replace(b, []byte("</head>"), []byte(head+"</head>"), 1)
			r.Body = io.NopCloser(bytes.NewReader(b))
			r.ContentLength = int64(len(b))
			r.Header.Set("Content-Length", strconv.Itoa(len(b)))
			r.Header.Del("ETag")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "OpenSurge unavailable", 503)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !strings.EqualFold(r.Host, host) {
			http.Error(w, "Unexpected host", 403)
			return
		}
		origin := r.Header.Get("Origin")
		read := r.Method == "GET" || r.Method == "HEAD"
		if (!read || len(r.Header.Values("Origin")) > 0) && (len(r.Header.Values("Origin")) != 1 || origin != "https://"+host) {
			http.Error(w, "Unexpected origin", 403)
			return
		}
		if r.URL.Path == "/enter" || r.URL.Path == "/bootstrap" || r.URL.Path == "/api/v1/session/bootstrap" {
			http.NotFound(w, r)
			return
		}
		if read {
			switch r.URL.Path {
			case "/manifest.webmanifest", "/pwa.js", "/sw.js", "/offline.html", "/icon-180.png", "/icon-192.png", "/icon-512.png":
				b, err := assets.ReadFile("static" + r.URL.Path)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
				switch {
				case strings.HasSuffix(r.URL.Path, ".js"):
					w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
				case r.URL.Path == "/manifest.webmanifest":
					w.Header().Set("Content-Type", "application/manifest+json")
				}
				http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(b))
				return
			}
		}
		proxy.ServeHTTP(w, r)
	})
}
func main() {
	host := os.Getenv("PWA_HOST")
	if !strings.HasSuffix(host, ".ts.net:8443") {
		log.Fatal("PWA_HOST must be a Tailnet hostname with port 8443")
	}
	backend, _ := url.Parse("http://127.0.0.1:61767")
	server := &http.Server{Addr: "127.0.0.1:61768", Handler: gateway(host, backend), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(server.ListenAndServe())
}

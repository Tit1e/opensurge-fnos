package controlapi

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
)

func (c *lanAccessController) initialPasswordPath() string {
	return filepath.Join(c.owner.store.Dir(), "initial-password")
}

// 飞牛只有一个常驻入口，首次访问者不能抢先设置管理密码。
func (c *lanAccessController) prepareNAS() error {
	if c.problem != "" {
		return fmt.Errorf("fnOS management configuration: %s", c.problem)
	}
	if c.config.Enabled {
		return nil
	}
	initial := randomToken(16)
	hash, err := hashLANPassword(initial)
	if err != nil {
		return err
	}
	if err := writeAtomic(c.initialPasswordPath(), []byte(initial+"\n"), 0600); err != nil {
		return err
	}
	c.config.Enabled = true
	c.config.PasswordHash = hash
	return c.persist(c.config)
}

func (s *Server) nasHandler() http.Handler {
	policy := s.loadDirectPolicy()
	routes := s.routes(func(next http.Handler) http.Handler {
		browser := s.lan.auth(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if secureEqual(r.Header.Get("Authorization"), "Bearer "+s.token) {
				next.ServeHTTP(w, r)
				return
			}
			browser.ServeHTTP(w, r)
		})
	}, false)
	s.lan.mu.Lock()
	generation := s.lan.generation
	s.lan.mu.Unlock()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !secureEqual(r.Header.Get("Authorization"), "Bearer "+s.token) {
			scheme := "http://"
			if requestIsHTTPS(r) {
				scheme = "https://"
			}
			if r.Header.Get("Origin") != scheme+r.Host {
				writeError(w, 403, "origin_rejected", "mutation origin is not allowed")
				return
			}
		}
		// NAS 的监听地址不会动态解绑，密码修改由上游会话撤销机制处理。
		ctx := context.WithValue(r.Context(), lanGenerationKey{}, generation)
		if policy.allows(r) {
			ctx = context.WithValue(ctx, directLANKey{}, true)
		}
		routes.ServeHTTP(w, r.WithContext(ctx))
	})
}

// NAS 没有 Finder，直接下载校验过的快照，避免在宿主机创建额外副本。
func (s *Server) handleNASDownload(w http.ResponseWriter, r *http.Request) {
	source, err := s.sourceByID(r.PathValue("id"))
	if err != nil {
		writeError(w, 404, "source_not_found", err.Error())
		return
	}
	data, _, err := readValidatedSourceSnapshot(s.store.Dir(), source)
	if err != nil {
		writeError(w, 409, "source_snapshot_unavailable", err.Error())
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="opensurge-source.yaml"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}

// 只授权单个 Host，不扩大直连免密网段。设置与主配置同卷，升级替换 Compose 时保留。
func tailscaleHost(configPath string) string {
	path := filepath.Join(filepath.Dir(configPath), "tailscale-host")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Size() > 32 {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(string(data)))
	if err != nil || !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
		return ""
	}
	return ip.String()
}

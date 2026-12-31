package controlapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

// 配置历史与系统升级归档分开。API 只接受内容摘要，不接受路径或外部归档。
type configCopy struct {
	Config, Overlay, Devices, DNS, Profile []byte
	Ads                                    []byte `json:",omitempty"`
}
type copyInfo struct {
	ID    string `json:"id"`
	At    int64  `json:"at"`
	Size  int64  `json:"size"`
	Valid bool   `json:"valid"`
}

func (s *Server) historyDir() string { return filepath.Join(s.store.Dir(), "config-history") }
func (s *Server) copyPaths() []string {
	return []string{s.configPath, filepath.Join(s.store.Dir(), "global-profile-overlay.yaml"), filepath.Join(filepath.Dir(s.configPath), "data", "device-policy.json"), filepath.Join(s.store.Dir(), "custom-dns.json"), s.adPath("ad-settings.json")}
}
func (c *configCopy) parts() []*[]byte {
	return []*[]byte{&c.Config, &c.Overlay, &c.Devices, &c.DNS, &c.Ads}
}
func (s *Server) captureCopy() (configCopy, error) {
	var c configCopy
	for i, path := range s.copyPaths() {
		data, err := os.ReadFile(path)
		if i > 0 && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return c, err
		}
		*c.parts()[i] = data
	}
	cfg, err := config.LoadRecovery(s.configPath)
	if err != nil {
		return c, err
	}
	if cfg.Mihomo.ProfileMode == config.MihomoProfileModeImported {
		c.Profile, err = os.ReadFile(cfg.Mihomo.Profile)
	}
	return c, err
}
func copyDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

var copyID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (s *Server) readCopy(id string) (configCopy, error) {
	var c configCopy
	if !copyID.MatchString(id) {
		return c, errors.New("invalid id")
	}
	data, err := os.ReadFile(filepath.Join(s.historyDir(), id+".json"))
	if err != nil || copyDigest(data) != id || json.Unmarshal(data, &c) != nil || len(c.Config) == 0 {
		return c, errors.New("invalid snapshot")
	}
	return c, nil
}
func (s *Server) listCopies() ([]copyInfo, error) {
	list := []copyInfo{}
	entries, err := os.ReadDir(s.historyDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !copyID.MatchString(id) || !e.Type().IsRegular() {
			continue
		}
		stat, err := e.Info()
		if err != nil {
			return nil, err
		}
		_, err = s.readCopy(id)
		list = append(list, copyInfo{id, stat.ModTime().UnixNano() / 1e6, stat.Size(), err == nil})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At > list[j].At })
	return list, nil
}
func (s *Server) retention() int {
	var n int
	if readJSON(filepath.Join(s.historyDir(), "keep.json"), &n) != nil || n < 2 || n > 100 {
		return 20
	}
	return n
}
func (s *Server) saveCopy(c configCopy, preserve string) (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	id := copyDigest(data)
	path := filepath.Join(s.historyDir(), id+".json")
	if err = writeAtomic(path, data, 0600); err != nil {
		return "", err
	}
	if _, err = s.readCopy(id); err != nil {
		return "", err
	}
	list, err := s.listCopies()
	if err != nil {
		return "", err
	}
	keep := s.retention() - 1
	if preserve != "" && preserve != id {
		keep--
	}
	for _, e := range list {
		if !e.Valid || e.ID == id || e.ID == preserve {
			continue
		}
		if keep > 0 {
			keep--
			continue
		}
		if err = os.Remove(filepath.Join(s.historyDir(), e.ID+".json")); err != nil {
			return "", err
		}
	}
	return id, nil
}
func (s *Server) configHistory(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" || r.Method == "HEAD" {
			next.ServeHTTP(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		switch path {
		case "adblock", "config", "profile-overlay", "custom-dns", "device-policy", "device-policy/rebind", "tailscale", "sources":
		default:
			if !strings.HasPrefix(path, "sources/") || !(strings.HasSuffix(path, "/apply") || strings.HasSuffix(path, "/refresh")) {
				next.ServeHTTP(w, r)
				return
			}
		}
		if !s.historyMu.TryLock() {
			writeError(w, 409, "busy", "Configuration busy")
			return
		}
		defer s.historyMu.Unlock()
		c, err := s.captureCopy()
		if err == nil {
			_, err = s.saveCopy(c, "")
		}
		if err != nil {
			s.bark.notify("backup", "配置备份失败，未执行本次编辑。")
			writeError(w, 500, "backup_failed", "Configuration backup failed")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (s *Server) writeCopy(c configCopy) error {
	for i, path := range s.copyPaths() {
		data := *c.parts()[i]
		if data == nil {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			continue
		}
		mode := os.FileMode(0600)
		if i == 0 || i == 2 {
			mode = 0640
		}
		if err := writeAtomic(path, data, mode); err != nil {
			return err
		}
	}
	return nil
}
func (s *Server) restoreCopy(ctx context.Context, target, old configCopy, deps profileApplyDeps) error {
	prev, err := config.Load(s.configPath)
	if err != nil {
		return err
	}
	running, err := deps.stateExists(prev)
	if err != nil {
		return err
	}
	// 只在原受管目录内恢复不可变的导入文件；不恢复鉴权、系统身份或实时 PID。
	if len(target.Profile) > 0 {
		path := filepath.Join(filepath.Dir(s.configPath), "data", "imported-profile-"+copyDigest(target.Profile)[:16]+".yaml")
		if fileDigest(path) != copyDigest(target.Profile) {
			if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
				return errors.New("profile conflict")
			}
			if err = writeAtomic(path, target.Profile, 0640); err != nil {
				return err
			}
		}
	}
	if len(target.Ads) > 0 {
		var a adSettings
		if json.Unmarshal(target.Ads, &a) != nil || !a.valid(prev) {
			return errors.New("invalid ad settings")
		}
	}
	committed := false
	apply := func() error {
		if e := s.writeCopy(target); e != nil {
			return e
		}
		cfg, e := config.Load(s.configPath)
		if e != nil {
			return e
		}
		if cfg.Runtime.Dir != prev.Runtime.Dir || cfg.DevicePolicy.File != prev.DevicePolicy.File || cfg.Mihomo.Binary != prev.Mihomo.Binary || cfg.DHCP.Binary != prev.DHCP.Binary || !reflect.DeepEqual(cfg.Tailscale, prev.Tailscale) {
			return errors.New("incompatible runtime")
		}
		if running && (!reflect.DeepEqual(cfg.Gateway, prev.Gateway) || !reflect.DeepEqual(cfg.DHCP, prev.DHCP) || !reflect.DeepEqual(cfg.Transparent, prev.Transparent) || !reflect.DeepEqual(cfg.DNS, prev.DNS)) {
			return errors.New("stop gateway before changing network")
		}
		if cfg.Mihomo.ProfileMode == config.MihomoProfileModeImported && fileDigest(cfg.Mihomo.Profile) != copyDigest(target.Profile) {
			return errors.New("profile digest mismatch")
		}
		if len(target.Overlay) > 0 {
			if _, e = mihomo.ParseProfileOverlay(target.Overlay); e != nil {
				return e
			}
		}
		if e = deps.validate(cfg); e != nil {
			return e
		}
		if running {
			committed = true
			return deps.reload(ctx, cfg)
		}
		return nil
	}
	if err = apply(); err != nil {
		rollback := s.writeCopy(old)
		if committed {
			result, restart := restorePreviousGateway(ctx, prev, rollback == nil, err, deps)
			if !result.PreviousGatewayReady || restart != nil {
				return errors.New("gateway rollback failed")
			}
		}
		return errors.Join(err, rollback)
	}
	select {
	case s.ads.wake <- struct{}{}:
	default:
	}
	return nil
}
func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request) {
	if !s.historyMu.TryLock() {
		writeError(w, 409, "busy", "Configuration busy")
		return
	}
	defer s.historyMu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPut {
		var in struct{ Keep int }
		if decodeJSON(r, &in, 128) != nil || in.Keep < 2 || in.Keep > 100 {
			writeError(w, 400, "invalid", "Keep 2–100")
			return
		}
		if writeAtomic(filepath.Join(s.historyDir(), "keep.json"), []byte(fmt.Sprint(in.Keep)), 0600) != nil {
			writeError(w, 500, "save_failed", "Cannot save")
			return
		}
	}
	if r.Method == http.MethodPost {
		var in struct{ ID string }
		if decodeJSON(r, &in, 256) != nil {
			writeError(w, 400, "invalid", "Invalid request")
			return
		}
		if !s.lifecycleMu.TryLock() {
			writeError(w, 409, "busy", "Gateway busy")
			return
		}
		defer s.lifecycleMu.Unlock()
		err := withConfigurationLock(s.configPath, in.ID != "", func() error {
			old, e := s.captureCopy()
			if e != nil {
				return e
			}
			if in.ID == "" {
				_, e = s.saveCopy(old, "")
				return e
			}
			target, e := s.readCopy(in.ID)
			if e != nil {
				return e
			}
			current, _ := json.Marshal(old)
			if r.Header.Get("If-Match") != `"`+copyDigest(current)+`"` {
				return errors.New("revision conflict")
			}
			if _, e = s.saveCopy(old, in.ID); e != nil {
				return e
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), gatewayOperationTimeout)
			defer cancel()
			return s.restoreCopy(ctx, target, old, defaultLockedProfileApplyDeps())
		})
		if err != nil {
			s.bark.notify("backup", "备份或恢复未完成，请核对网关状态。")
			writeError(w, 409, "backup_failed", "Backup or restore failed; check integrity, network topology and gateway status")
			return
		}
		msg := "手动配置备份已通过校验。"
		if in.ID != "" {
			msg = "历史配置已恢复。"
		}
		s.bark.notify("backup", msg)
	}
	list, err := s.listCopies()
	c, e := s.captureCopy()
	if err != nil || e != nil {
		writeError(w, 500, "read_failed", "Cannot read history")
		return
	}
	raw, _ := json.Marshal(c)
	writeJSON(w, 200, map[string]any{"copies": list, "keep": s.retention(), "revision": copyDigest(raw)})
}

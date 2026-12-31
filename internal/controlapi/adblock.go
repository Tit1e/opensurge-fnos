package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
)

const baseAds = "global-adblock"

var adFeeds = map[string]string{
	"anti-ad": "privacy-protection-tools/anti-AD/master/anti-ad-domains.txt",
	"adrules": "Cats-Team/AdRules/main/domain.txt",
}
var feedPath = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9._-]+/[a-zA-Z0-9_-]+/([a-zA-Z0-9._-]+/)*[a-zA-Z0-9._-]+\.txt$`)

type adEntry struct {
	Domain   string `json:"domain"`
	Suffix   bool   `json:"suffix"`
	Allow    bool   `json:"allow"`
	Disabled bool   `json:"disabled"`
	Note     string `json:"note"`
	Until    int64  `json:"until"`
}
type adSettings struct {
	Enabled bool              `json:"enabled"`
	Pause   int64             `json:"pause"`
	Sources []string          `json:"sources"`
	Feed    string            `json:"feed"`
	Devices map[string]string `json:"devices"`
	Entries []adEntry         `json:"entries"`
}
type adSource struct {
	Count   int   `json:"count"`
	Updated int64 `json:"updated"`
	Attempt int64 `json:"attempt"`
	Failed  bool  `json:"failed"`
}
type adMonitor struct {
	run  sync.Mutex
	last time.Time
	wake chan struct{}
}

func (s *Server) adPath(name string) string { return filepath.Join(s.store.Dir(), name) }

func adValidDomain(domain string) bool {
	return len(domain) <= 253 && dashboardDomain.MatchString(domain) && net.ParseIP(domain) == nil
}

func (a *adSettings) valid(cfg config.Config) bool {
	if a.Sources == nil || a.Entries == nil || a.Devices == nil || len(a.Entries) > 2000 || len(a.Devices) > 256 || a.Pause < 0 || a.Pause > time.Now().Unix()+3600 {
		return false
	}
	if a.Feed != "" && (!feedPath.MatchString(a.Feed) || len(a.Feed) > 240 || strings.Contains(a.Feed, "..") || strings.Contains(a.Feed, "/./")) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range a.Sources {
		if seen[id] || !(id == baseAds || adFeeds[id] != "" || id == "custom-feed" && a.Feed != "") {
			return false
		}
		seen[id] = true
	}
	scope, err := cfg.LANScope()
	for ip, mode := range a.Devices {
		addr := net.ParseIP(ip)
		if err != nil || addr.To4() == nil || addr.String() != ip || !scope.UsableHost(addr) || ip == cfg.Gateway.LANIP || (mode != "on" && mode != "off") {
			return false
		}
	}
	for i := range a.Entries {
		e := &a.Entries[i]
		e.Domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(e.Domain), "."))
		key := fmt.Sprint(e.Allow, e.Suffix, e.Domain)
		if seen[key] || !adValidDomain(e.Domain) || len(e.Note) > 256 || e.Until < 0 || e.Until > time.Now().Unix()+86400 {
			return false
		}
		seen[key] = true
	}
	return true
}

func (s *Server) loadAds() (adSettings, string, error) {
	p := s.adPath("ad-settings.json")
	b, err := os.ReadFile(p)
	a := adSettings{Enabled: true, Sources: []string{baseAds}, Devices: map[string]string{}, Entries: []adEntry{}}
	if os.IsNotExist(err) {
		return a, copyDigest(nil), nil
	}
	if err != nil {
		return a, "", err
	}
	err = json.Unmarshal(b, &a)
	return a, copyDigest(b), err
}

func adFile(id, feed string) string {
	if id == "custom-feed" {
		return "custom-" + copyDigest([]byte(feed))
	}
	return id
}

func (s *Server) sourceState(id, feed string) adSource {
	var state adSource
	_ = readJSON(s.adPath(adFile(id, feed)+".status.json"), &state)
	return state
}

// 仅处理逐行域名，拒绝上游意外返回 HTML、语法变更或大幅缩水的列表。
func normalizeAds(raw []byte, minimum, previous int) ([]byte, int, error) {
	set := map[string]bool{}
	invalid := 0
	for _, line := range strings.Split(string(raw), "\n") {
		d := strings.TrimSpace(line)
		if d == "" || strings.HasPrefix(d, "#") || strings.HasPrefix(d, "!") {
			continue
		}
		d = strings.ToLower(strings.TrimPrefix(d, "+."))
		if !adValidDomain(d) {
			invalid++
			continue
		}
		set[d] = true
		if len(set) > 400000 {
			return nil, 0, errors.New("too many rules")
		}
	}
	if len(set) < minimum || len(set)*2 < previous || invalid*100 > len(set) {
		return nil, 0, errors.New("abnormal list")
	}
	out := make([]string, 0, len(set))
	for d := range set {
		out = append(out, d)
	}
	sort.Strings(out)
	return []byte(strings.Join(out, "\n")), len(out), nil
}

func (s *Server) fetchAds(ctx context.Context, id, feed string, prev int) (int, error) {
	path := adFeeds[id]
	min := 1000
	if id == "custom-feed" {
		path = feed
		min = 1
	}
	if !feedPath.MatchString(path) || strings.Contains(path, "..") || strings.Contains(path, "/./") {
		return 0, errors.New("invalid feed")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://raw.githubusercontent.com/"+path, nil)
	if err != nil {
		return 0, err
	}
	client := newCheckClient().client
	client.Timeout = 25 * time.Second
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return 0, errors.New("HTTP error")
	}
	const limit = 12 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return 0, errors.New("invalid response")
	}
	data, n, err := normalizeAds(raw, min, prev)
	if err != nil {
		return 0, err
	}
	file := s.adPath(adFile(id, feed) + ".domains")
	if copyDigest(data) != fileDigest(file) {
		err = writeAtomic(file, data, 0600)
	}
	return n, err
}

func regularAdCache(path string) bool {
	st, e := os.Lstat(path)
	return e == nil && st.Mode().IsRegular() && st.Size() > 0
}

func (s *Server) updateAds(ctx context.Context, only string) error {
	if !s.ads.run.TryLock() {
		return errors.New("busy")
	}
	defer s.ads.run.Unlock()
	a, _, err := s.loadAds()
	if err != nil {
		return err
	}
	if only != "" {
		if time.Since(s.ads.last) < 10*time.Second {
			return errors.New("cooldown")
		}
		s.ads.last = time.Now()
	}
	for _, id := range a.Sources {
		if only != "" && id != only {
			continue
		}
		if id != baseAds && id != "custom-feed" && adFeeds[id] == "" {
			continue
		}
		status := s.sourceState(id, a.Feed)
		now := time.Now().Unix()
		wait := int64(86400)
		if status.Failed {
			wait = 3600
		}
		if id == baseAds {
			wait = 900
		}
		if only == "" && now-status.Attempt < wait && (id == baseAds || status.Failed || regularAdCache(s.adPath(adFile(id, a.Feed)+".domains"))) {
			continue
		}
		oldFailed := status.Failed
		status.Attempt = now
		var count int
		if id == baseAds {
			// 原有 MRS 更新周期由 Mihomo 维护，只读取健康状态，不重复定时下载。
			cfg, e := config.LoadRuntime(s.configPath)
			if e != nil {
				return e
			}
			p, e := mihomo.AdProvider(ctx, cfg, only != "")
			if e != nil && only == "" {
				if _, offline := mihomo.FetchVersion(ctx, cfg); offline != nil {
					continue
				}
			}
			err = e
			count = p.RuleCount
			if err == nil {
				updated, e := time.Parse(time.RFC3339Nano, p.UpdatedAt)
				if e == nil {
					status.Updated = updated.Unix()
					if now-status.Updated > 2*86400 {
						err = errors.New("stale")
					}
				}
			}
		} else {
			count, err = s.fetchAds(ctx, id, a.Feed, status.Count)
			if err == nil {
				status.Updated = now
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		status.Failed = err != nil
		if err == nil {
			status.Count = count
		}
		b, _ := json.Marshal(status)
		if e := writeAtomic(s.adPath(adFile(id, a.Feed)+".status.json"), b, 0600); e != nil {
			return e
		}
		if oldFailed != status.Failed {
			msg := "广告规则源已恢复："
			if status.Failed {
				msg = "广告规则源更新异常，请检查："
			}
			s.bark.notify("network", msg+id)
		}
		if only != "" {
			return err
		}
	}
	if only != "" {
		return errors.New("inactive source")
	}
	return nil
}

func (s *Server) monitorAds(ctx context.Context) {
	t := time.NewTimer(25 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.ads.wake:
		}
		_ = s.updateAds(ctx, "")
		t.Reset(time.Minute)
	}
}

func (s *Server) handleAds(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "POST" {
		var in struct {
			Source string `json:"source"`
		}
		if decodeJSON(r, &in, 256) != nil || in.Source == "" {
			writeError(w, 400, "invalid", "Invalid source")
			return
		}
		if s.updateAds(r.Context(), in.Source) != nil {
			writeError(w, 409, "refresh_failed", "Refresh failed or rate limited")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	a, rev, err := s.loadAds()
	if err != nil {
		writeError(w, 500, "invalid", "Cannot read ad settings")
		return
	}
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		writeError(w, 503, "unavailable", "Configuration unavailable")
		return
	}
	if r.Method == "PUT" {
		if r.Header.Get("If-Match") != `"`+rev+`"` {
			writeError(w, 409, "conflict", "Refresh before editing")
			return
		}
		var input adSettings
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		if decodeJSON(r, &input, (2<<20)+1) != nil || !input.valid(cfg) {
			writeError(w, 400, "invalid", "Invalid domain, source or LAN address")
			return
		}
		b, _ := json.Marshal(input)
		if writeAtomic(s.adPath("ad-settings.json"), b, 0600) != nil {
			writeError(w, 500, "save_failed", "Cannot save settings")
			return
		}
		select {
		case s.ads.wake <- struct{}{}:
		default:
		}
		writeJSON(w, 200, map[string]any{"settings": input, "revision": copyDigest(b)})
		return
	}
	var history struct {
		Days   map[string]int `json:"days"`
		Recent []struct {
			At     int64  `json:"at"`
			Day    string `json:"day"`
			Domain string `json:"domain"`
			IP     string `json:"ip"`
			Source string `json:"source"`
		} `json:"recent"`
	}
	_ = readJSON(s.adPath("ad-history.json"), &history)
	for i := range history.Recent {
		h := &history.Recent[i]
		h.Day = time.Unix(h.At, 0).Format("2006-01-02")
	}
	sources := map[string]adSource{}
	for _, id := range []string{baseAds, "anti-ad", "adrules", "custom-feed"} {
		sources[id] = s.sourceState(id, a.Feed)
	}
	if p, e := mihomo.AdProvider(r.Context(), cfg, false); e == nil {
		v := sources[baseAds]
		v.Count = p.RuleCount
		if updated, e := time.Parse(time.RFC3339Nano, p.UpdatedAt); e == nil {
			v.Updated = updated.Unix()
		}
		sources[baseAds] = v
	}
	now := time.Now()
	dates := []string{}
	for i := -6; i <= 0; i++ {
		dates = append(dates, now.AddDate(0, 0, i).Format("2006-01-02"))
	}
	stats := mihomo.ReadAdStats(r.Context(), cfg)
	writeJSON(w, 200, map[string]any{"settings": a, "revision": rev, "history": history, "sources": sources, "now": now.Unix(), "dates": dates, "active": stats != nil && !stats.Disabled && os.Getenv("OPENSURGE_AD_DIR") == s.store.Dir()})
}

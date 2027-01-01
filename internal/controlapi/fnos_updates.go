package controlapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const fnosVersion = "v0.5.3"
const releasesURL = "https://github.com/Tit1e/opensurge-fnos/releases/"
const releasesAPI = "https://api.github.com/repos/Tit1e/opensurge-fnos/releases/latest"

var stableTag = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var updateUnavailable = errors.New("release unavailable")

type releaseInfo struct {
	Tag        string `json:"tag_name"`
	Notes      string `json:"body"`
	Published  string `json:"published_at"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	File       string `json:"file"`
	SHA        string `json:"sha256"`
}
type updateStatus struct {
	Current string       `json:"current"`
	Arch    string       `json:"arch"`
	Checked int64        `json:"checked"`
	Failed  bool         `json:"failed"`
	Newer   bool         `json:"newer"`
	Release *releaseInfo `json:"release"`
	Tunnel  tunnelStatus `json:"tunnel"`
}
type tunnelStatus struct {
	State    string `json:"state"`
	At       int64  `json:"at"`
	Failures int    `json:"failures"`
	Last     int64  `json:"last"`
}
type updateMonitor struct {
	mu         sync.Mutex
	run        sync.Mutex
	status     updateStatus
	next       time.Time
	downloadAt time.Time
}

func newerRelease(tag, current string) bool {
	if !stableTag.MatchString(tag) || !stableTag.MatchString(current) {
		return false
	}
	a, b := strings.Split(tag[1:], "."), strings.Split(current[1:], ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func releaseFile(tag, arch string) string {
	suffix := map[string]string{"amd64": "x86", "arm64": "arm"}[arch]
	if suffix == "" || !stableTag.MatchString(tag) {
		return ""
	}
	return "opensurge_" + tag[1:] + "_" + suffix + ".fpk"
}

func releaseClient() *http.Client {
	c := newCheckClient().client
	c.Timeout = 20 * time.Second
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) != 1 || req.URL.Scheme != "https" || req.URL.Host != "release-assets.githubusercontent.com" || req.URL.User != nil || !strings.HasPrefix(via[0].URL.String(), releasesURL+"download/") {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return c
}

func releaseRead(ctx context.Context, c *http.Client, endpoint string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OpenSurge-fnOS-Updater")
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if endpoint == releasesURL+"latest" && res.StatusCode == 302 {
		loc, err := res.Location()
		if err != nil || !strings.HasPrefix(loc.String(), releasesURL+"tag/") {
			return nil, updateUnavailable
		}
		return []byte(strings.TrimPrefix(loc.String(), releasesURL+"tag/")), nil
	}
	if res.StatusCode != 200 {
		return nil, updateUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, updateUnavailable
	}
	return data, nil
}

func latestRelease(ctx context.Context, c *http.Client, arch string) (*releaseInfo, error) {
	var info releaseInfo
	raw, err := releaseRead(ctx, c, releasesAPI, 256<<10)
	if err != nil {
		// 共享出口可能耗尽匿名 API 额度，只解析官方跳转中的版本号。
		tag, err := releaseRead(ctx, c, releasesURL+"latest", 0)
		if err != nil {
			return nil, err
		}
		info.Tag = string(tag)
	} else if json.Unmarshal(raw, &info) != nil || info.Draft || info.Prerelease {
		return nil, updateUnavailable
	}
	info.File = releaseFile(info.Tag, arch)
	info.SHA = ""
	if info.File == "" {
		return nil, updateUnavailable
	}
	sums, err := releaseRead(ctx, c, releasesURL+"download/"+info.Tag+"/SHA256SUMS", 4096)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(sums), "\n") {
		parts := strings.Fields(line)
		if len(parts) == 2 && parts[1] == info.File {
			if info.SHA != "" || !copyID.MatchString(parts[0]) {
				return nil, updateUnavailable
			}
			info.SHA = parts[0]
		}
	}
	if info.SHA == "" {
		return nil, updateUnavailable
	}
	return &info, nil
}

func (s *Server) checkRelease(ctx context.Context, manual bool) {
	m := &s.updates
	if !m.run.TryLock() {
		return
	}
	defer m.run.Unlock()
	now := time.Now()
	if now.Before(m.next) && (!manual || now.Unix()-m.snapshot().Checked < 60) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	info, err := latestRelease(ctx, releaseClient(), runtime.GOARCH)
	m.mu.Lock()
	m.status.Checked = now.Unix()
	m.status.Failed = err != nil
	if err == nil {
		m.status.Release = info
		m.status.Newer = newerRelease(info.Tag, fnosVersion)
	}
	m.mu.Unlock()
	m.next = now.Add(24 * time.Hour)
	if err != nil {
		m.next = now.Add(time.Hour)
		return
	}
	if newerRelease(info.Tag, fnosVersion) && s.bark != nil {
		marker := filepath.Join(s.store.Dir(), "update-notified")
		last, _ := os.ReadFile(marker)
		if string(last) != info.Tag {
			s.bark.mu.Lock()
			defer s.bark.mu.Unlock()
			if s.bark.allowed("network") {
				s.bark.enqueue("network", "发现 OpenSurge for fnOS "+info.Tag+"，请在系统更新中查看。")
				_ = writeAtomic(marker, []byte(info.Tag), 0600)
			}
		}
	}
}

func (m *updateMonitor) snapshot() updateStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.status
	v.Arch = runtime.GOARCH
	v.Current = fnosVersion
	return v
}

func (s *Server) monitorUpdates(ctx context.Context) {
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.checkRelease(ctx, false)
			timer.Reset(time.Minute)
		}
	}
}

func (s *Server) handleUpdates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost {
		s.checkRelease(r.Context(), true)
	}
	v := s.updates.snapshot()
	_ = readJSON(filepath.Join(s.store.Dir(), "tunnel-watch.json"), &v.Tunnel)
	writeJSON(w, 200, v)
}

func (s *Server) handleUpdateDownload(w http.ResponseWriter, r *http.Request) {
	m := &s.updates
	if !m.run.TryLock() {
		writeError(w, 409, "busy", "Busy")
		return
	}
	defer m.run.Unlock()
	v := m.snapshot()
	a := v.Release
	if a == nil || v.Failed || !v.Newer || r.URL.Query().Get("tag") != a.Tag || time.Since(time.Unix(v.Checked, 0)) > 25*time.Hour {
		writeError(w, 409, "update_unavailable", "Check for updates first")
		return
	}
	if time.Since(m.downloadAt) < 15*time.Second {
		writeError(w, 429, "limited", "Retry later")
		return
	}
	m.downloadAt = time.Now()
	data, err := releaseRead(r.Context(), releaseClient(), releasesURL+"download/"+a.Tag+"/"+url.PathEscape(a.File), 16<<20)
	if err != nil || !verifiedPackage(data, a.SHA) {
		writeError(w, 502, "update_invalid", "Download or checksum failed")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+a.File+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func verifiedPackage(data []byte, expected string) bool {
	d := sha256.Sum256(data)
	return len(data) > 0 && hex.EncodeToString(d[:]) == expected
}

package controlapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// 接收设备只由宿主机配对，局域网免密用户不能读取密钥或替换收件人。
type barkSettings struct {
	Smart         bool `json:"smart"`
	Devices       bool `json:"devices"`
	Enabled       bool `json:"enabled"`
	AI            bool `json:"ai"`
	Network       bool `json:"network"`
	Subscriptions bool `json:"subscriptions"`
}
type barkEvent struct {
	At         int64  `json:"at"`
	Category   string `json:"category"`
	Body       string `json:"body"`
	Status     string `json:"status"`
	generation int
}
type barkNotifier struct {
	mu         sync.Mutex
	dir        string
	settings   barkSettings
	client     *http.Client
	queue      chan *barkEvent
	history    []*barkEvent
	lastTest   time.Time
	generation int
}

func newBark(dir string) *barkNotifier {
	b := &barkNotifier{dir: dir, queue: make(chan *barkEvent, 32), client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	var prefs barkSettings
	if readJSON(filepath.Join(dir, "bark.json"), &prefs) == nil {
		b.settings = prefs
	} else {
		b.settings = barkSettings{AI: true, Network: true, Subscriptions: true}
	}
	return b
}

var barkKeyFormat = regexp.MustCompile(`^[A-Za-z0-9_-]{12,128}$`)

func (b *barkNotifier) key() string {
	path := filepath.Join(b.dir, "bark-device-key")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 256 {
		return ""
	}
	data, err := os.ReadFile(path)
	key := strings.TrimSpace(string(data))
	if err != nil || !barkKeyFormat.MatchString(key) {
		return ""
	}
	return key
}

func (b *barkNotifier) allowed(category string) bool {
	p := b.settings
	return p.Enabled && (category == "test" || category == "smart" && p.Smart || category == "devices" && p.Devices || category == "ai" && p.AI || (category == "network" || category == "backup") && p.Network || category == "subscriptions" && p.Subscriptions)
}

func (b *barkNotifier) notify(category, body string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.allowed(category) {
		return
	}
	b.enqueue(category, body)
}

// 只排队，不在网关生命周期锁或自动切换路径中等待外部请求。
func (b *barkNotifier) enqueue(category, body string) {
	e := &barkEvent{At: time.Now().Unix(), Category: category, Body: body, Status: "pending", generation: b.generation}
	b.history = append([]*barkEvent{e}, b.history...)
	if len(b.history) > 50 {
		b.history = b.history[:50]
	}
	select {
	case b.queue <- e:
	default:
		e.Status = "failed"
	}
}

func (b *barkNotifier) send(ctx context.Context, body string) (ok, retry bool) {
	key := b.key()
	if key == "" {
		return false, false
	}
	payload, _ := json.Marshal(map[string]string{"device_key": key, "title": "OpenSurge", "body": body, "group": "OpenSurge"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.day.app/push", bytes.NewReader(payload))
	if err != nil {
		return false, false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return false, true
	}
	defer resp.Body.Close()
	var reply struct {
		Code int `json:"code"`
	}
	if resp.StatusCode != 200 {
		return false, resp.StatusCode >= 500 || resp.StatusCode == 429
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&reply) != nil {
		return false, false
	}
	return reply.Code == 200, reply.Code >= 500 || reply.Code == 429
}

func (b *barkNotifier) deliver(ctx context.Context, e *barkEvent) {
	for _, delay := range []time.Duration{0, 10 * time.Second, 30 * time.Second} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		b.mu.Lock()
		if !b.allowed(e.Category) || e.generation != b.generation {
			e.Status = "cancelled"
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
		ok, retry := b.send(ctx, e.Body)
		if ok {
			b.mu.Lock()
			e.Status = "accepted"
			b.mu.Unlock()
			return
		}
		if !retry {
			break
		}
	}
	b.mu.Lock()
	e.Status = "failed"
	b.mu.Unlock()
}

func (b *barkNotifier) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-b.queue:
			b.deliver(ctx, e)
		}
	}
}

func (s *Server) handleBark(w http.ResponseWriter, r *http.Request) {
	b := s.bark
	var next barkSettings
	if r.Method == http.MethodPut && decodeJSON(r, &next, 1024) != nil {
		writeError(w, 400, "invalid_settings", "Invalid notification settings")
		return
	}
	paired := b.key() != ""
	b.mu.Lock()
	switch r.Method {
	case http.MethodPut:
		if next.Enabled && !paired {
			b.mu.Unlock()
			writeError(w, 409, "not_paired", "Bark device key unavailable")
			return
		}
		data, _ := json.Marshal(next)
		if writeAtomic(filepath.Join(b.dir, "bark.json"), data, 0600) != nil {
			b.mu.Unlock()
			writeError(w, 500, "save_failed", "Cannot save settings")
			return
		}
		if b.settings != next {
			b.generation++
			b.settings = next
		}
	case http.MethodPost:
		if !paired || !b.settings.Enabled {
			b.mu.Unlock()
			writeError(w, 409, "disabled", "Bark is not enabled")
			return
		}
		if time.Since(b.lastTest) < time.Minute {
			b.mu.Unlock()
			writeError(w, 429, "rate_limit", "One test per minute")
			return
		}
		b.lastTest = time.Now()
		b.enqueue("test", "测试通知：请在 iPhone 上确认收到这条消息。")
	}
	events := make([]barkEvent, len(b.history))
	for i, e := range b.history {
		events[i] = *e
	}
	prefs := b.settings
	b.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"settings": prefs, "paired": paired, "events": events})
}

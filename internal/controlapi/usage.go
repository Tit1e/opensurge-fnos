package controlapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"open-mihomo-gateway/internal/config"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type volume struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

func (v volume) add(b volume) volume { return volume{v.Up + b.Up, v.Down + b.Down} }
func (v volume) delta(b volume) volume {
	return volume{counterDelta(v.Up, b.Up), counterDelta(v.Down, b.Down)}
}

type usageBucket struct {
	At      int64             `json:"at"`
	Total   volume            `json:"total"`
	Devices map[string]volume `json:"devices"`
	Routes  map[string]volume `json:"routes"`
	Seconds int64             `json:"seconds"`
}

func bucket(at int64) *usageBucket {
	return &usageBucket{At: at, Devices: map[string]volume{}, Routes: map[string]volume{}}
}
func (b *usageBucket) merge(x *usageBucket) {
	b.Total = b.Total.add(x.Total)
	b.Seconds += x.Seconds
	for k, v := range x.Devices {
		b.Devices[k] = b.Devices[k].add(v)
	}
	for k, v := range x.Routes {
		b.Routes[k] = b.Routes[k].add(v)
	}
}

type usageData struct {
	Hours       map[int64]*usageBucket
	Days        map[int64]*usageBucket
	Names       map[string]string
	Seen        map[string]int64
	Initialized bool
}
type usageBook struct {
	media map[mediaKey]mediaWindow
	sync.Mutex
	usageData
	path            string
	last            time.Time
	counters        volume
	previous        map[string]volume
	pending         map[string]bool
	lastWrite       time.Time
	failed, invalid bool
}

func newUsageBook(dir string) *usageBook {
	u := &usageBook{path: filepath.Join(dir, "traffic-history.json"), pending: map[string]bool{}}
	var data usageData
	err := readJSON(u.path, &data)
	if !errors.Is(err, os.ErrNotExist) {
		u.invalid = err != nil || data.Hours == nil || data.Days == nil || data.Seen == nil || data.Names == nil
		for _, items := range []map[int64]*usageBucket{data.Hours, data.Days} {
			for _, x := range items {
				if x == nil || x.Devices == nil || x.Routes == nil {
					u.invalid = true
				}
			}
		}
	}
	if !u.invalid && err == nil {
		u.usageData = data
	} else {
		u.usageData = usageData{Hours: map[int64]*usageBucket{}, Days: map[int64]*usageBucket{}, Names: map[string]string{}, Seen: map[string]int64{}}
	}
	return u
}
func (u *usageBook) flush(now time.Time) {
	if u.invalid {
		return
	}
	raw, err := json.Marshal(u.usageData)
	u.failed = err != nil || writeAtomic(u.path, raw, 0600) != nil
	u.lastWrite = now
}
func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}
func (u *usageBook) prune(now time.Time) {
	for k, v := range u.media {
		if now.Unix()-v.at > 1800 {
			delete(u.media, k)
		}
	}
	for k := range u.Hours {
		if k < now.Unix()-48*3600 {
			delete(u.Hours, k)
		}
	}
	cutoff := dayOf(now).AddDate(0, 0, -34).Unix()
	used := map[string]bool{}
	for k, b := range u.Days {
		if k < cutoff {
			delete(u.Days, k)
			continue
		}
		for id := range b.Devices {
			used[id] = true
		}
	}
	for id := range u.Names {
		if !used[id] {
			delete(u.Names, id)
		}
	}
	for id, at := range u.Seen {
		if at < cutoff {
			delete(u.Seen, id)
		}
	}
}
func routeOf(c ObservedConnection) string {
	if len(c.Chains) == 0 {
		return "unknown"
	}
	if len(c.ProviderChains) == len(c.Chains) && c.ProviderChains[0] != "" {
		return "provider:" + c.ProviderChains[0]
	}
	if strings.EqualFold(c.Chains[0], "DIRECT") {
		return "direct"
	}
	return "unknown"
}

// 仅保存各维度的增量。短连接消失后的尾流由内核总量补齐，不能按当前节点反推归属。
func (u *usageBook) sample(x ConnectionsResponse) int {
	u.Lock()
	defer u.Unlock()
	now := x.SampledAt.Local()
	if !now.After(u.last) || x.ConnectionError != "" || u.invalid {
		return 0
	}
	fresh := !u.last.IsZero() && now.Sub(u.last) <= 15*time.Second && x.counter.Up >= u.counters.Up && x.counter.Down >= u.counters.Down
	next := map[string]volume{}
	seen := map[string]bool{}
	notices := 0
	for _, r := range x.Devices {
		if r.Key == "" {
			continue
		}
		name := r.Name
		if name == "" {
			name = r.IP
		}
		u.Names[r.Key] = name
		if !r.Online || r.ActiveConnections == 0 {
			continue
		}
		seen[r.Key] = true
		if u.Seen[r.Key] == 0 && u.Initialized && fresh {
			if !u.pending[r.Key] {
				continue
			}
			notices++
		}
		u.Seen[r.Key] = now.Unix()
	}
	u.pending = seen
	u.Initialized = true
	b := bucket(now.Unix())
	remaining := volume{}
	if fresh {
		b.Total = x.counter.delta(u.counters)
		remaining = b.Total
		b.Seconds = int64(now.Sub(u.last).Round(time.Second) / time.Second)
	}
	for _, c := range x.Connections {
		if c.ID == "" {
			continue
		}
		cur := volume{c.Upload, c.Download}
		next[c.ID] = cur
		if !fresh {
			continue
		}
		prev, found := u.previous[c.ID]
		if !found {
			start, err := time.Parse(time.RFC3339Nano, c.Start)
			if err != nil || start.Before(u.last) || start.After(now) {
				continue
			}
		}
		v := cur.delta(prev)
		v.Up = min(v.Up, remaining.Up)
		v.Down = min(v.Down, remaining.Down)
		if v == (volume{}) {
			continue
		}
		remaining = remaining.delta(v)
		u.captureMedia(c, v.Down, now.Unix(), b.Seconds)
		owner := c.OwnerKey
		if owner == "" {
			owner = unclassifiedOwner
		}
		b.Devices[owner] = b.Devices[owner].add(v)
		k := routeOf(c)
		b.Routes[k] = b.Routes[k].add(v)
	}
	if fresh {
		b.Devices[unclassifiedOwner] = b.Devices[unclassifiedOwner].add(remaining)
		b.Routes["unknown"] = b.Routes["unknown"].add(remaining)
		for _, set := range []struct {
			m  map[int64]*usageBucket
			at int64
		}{{u.Hours, now.Truncate(time.Hour).Unix()}, {u.Days, dayOf(now).Unix()}} {
			if set.m[set.at] == nil {
				set.m[set.at] = bucket(set.at)
			}
			set.m[set.at].merge(b)
		}
	}
	u.previous = next
	u.last = now
	u.counters = x.counter
	if notices > 0 || now.Sub(u.lastWrite) >= time.Minute {
		u.prune(now)
		u.flush(now)
	}
	if u.failed {
		return 0
	}
	return notices
}
func (s *Server) monitorUsage(ctx context.Context) {
	if s.usage == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			s.usage.Lock()
			s.usage.flush(time.Now())
			s.usage.Unlock()
			return
		case <-ticker.C:
			cfg, err := config.LoadRuntime(s.configPath)
			if err != nil {
				continue
			}
			read, cancel := context.WithTimeout(ctx, 4*time.Second)
			x := s.observeConnections(read, cfg)
			cancel()
			if n := s.usage.sample(x); n > 0 {
				s.bark.notify("devices", "发现新的活跃设备，请在设备列表核对。未登记设备按 IP 识别。")
			}
		}
	}
}
func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	u := s.usage
	now := time.Now()
	today := dayOf(now)
	span := r.URL.Query().Get("span")
	start := today
	count := 1
	hourly := false
	switch span {
	case "today":
	case "month":
		count = today.Day()
	case "7d":
		count = 7
	case "30d":
		count = 30
	case "24h":
		hourly = true
		count = 24
	default:
		writeError(w, 400, "invalid", "Invalid range")
		return
	}
	u.Lock()
	defer u.Unlock()
	source := u.Days
	step := 24 * time.Hour
	if hourly {
		source = u.Hours
		start = now.Truncate(time.Hour)
		step = time.Hour
	}
	result := bucket(start.Add(-time.Duration(count-1) * step).Unix())
	points := []*usageBucket{}
	names := map[string]string{}
	for i := count - 1; i >= 0; i-- {
		at := start.Add(-time.Duration(i) * step).Unix()
		b := source[at]
		if b == nil {
			b = bucket(at)
		}
		result.merge(b)
		points = append(points, &usageBucket{At: at, Total: b.Total, Seconds: b.Seconds})
	}
	for k := range result.Devices {
		names[k] = u.Names[k]
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"span": span, "points": points, "usage": result, "names": names, "fault": u.failed || u.invalid, "stale": time.Since(u.last) > 15*time.Second})
}

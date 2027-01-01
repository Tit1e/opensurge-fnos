package controlapi

import (
	"context"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/mihomo"
	"time"
)

func mediaService(service string) bool { return service == mihomo.MediaGroup || service == "Netflix" }

type mediaSample struct {
	At       int64 `json:"at"`
	Speed    int64 `json:"speed"`
	Observed int64 `json:"observed"`
	Samples  int   `json:"samples"`
	Score    int   `json:"score"`
}
type mediaKey struct{ group, provider, node string }
type mediaWindow struct {
	at             int64
	bytes, seconds int64
	samples        int
}

// 仅累计实际有下载的五秒窗口，不存储域名和 URL。相同节点并发的视频分段合并计量。
func (u *usageBook) captureMedia(c ObservedConnection, down, at, seconds int64) {
	if down == 0 || seconds <= 0 || len(c.Chains) < 2 || len(c.Chains) != len(c.ProviderChains) || c.ProviderChains[0] == "" {
		return
	}
	for _, group := range c.Chains[1:] {
		if !mediaService(group) {
			continue
		}
		if u.media == nil {
			u.media = map[mediaKey]mediaWindow{}
		}
		k := mediaKey{group, c.ProviderChains[0], c.Chains[0]}
		v := u.media[k]
		if at-v.at > 1800 {
			v = mediaWindow{}
		}
		if at != v.at {
			v.seconds += seconds
			v.samples++
		}
		v.at = at
		v.bytes += down
		u.media[k] = v
		return
	}
}
func (s *Server) mediaQuality(group string, node mihomo.ProxyHealth, now int64) mediaSample {
	if !mediaService(group) || s.usage == nil {
		return mediaSample{}
	}
	v := s.smart.data.Speed[group+"/"+node.ProbeID]
	if now-v.At > 7200 {
		v = mediaSample{}
	}
	s.usage.Lock()
	w := s.usage.media[mediaKey{group, node.Provider, node.Name}]
	s.usage.Unlock()
	if w.seconds > 0 && now-w.at <= 1800 {
		v.Observed = w.bytes / w.seconds
		v.Samples = w.samples
	}
	// 主动下载最多贡献 30 分，真实传输仅提供最高 10 分正向证据，低码率不触发降级。
	if v.Speed > 0 {
		v.Score = int(min(int64(30), v.Speed*30/(4<<20)))
	}
	if v.Samples >= 3 {
		v.Score += int(min(int64(10), v.Observed*10/(2<<20)))
	}
	return v
}
func (s *Server) measureMedia(ctx context.Context, cfg config.Config, r aiRoute, active mihomo.ProxyHealth, candidates []mihomo.ProxyHealth, now int64) {
	c := s.smart
	if !mediaService(r.service) || now-c.data.Tested[r.service] < 3600 || ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	c.data.Tested[r.service] = now
	ok := c.save()
	c.mu.Unlock()
	if !ok {
		return
	}
	// 每组每小时至多两次，每次 256 KiB。失败也占额度，避免服务异常时重复下载。
	targets := []mihomo.ProxyHealth{active}
	if len(candidates) > 0 {
		targets = append(targets, candidates[int(now/3600)%min(3, len(candidates))])
	}
	for _, n := range targets {
		if ctx.Err() != nil {
			return
		}
		v := mihomo.CheckAIProvider(ctx, cfg, r.selector, "speed256", n)
		if v.Code != 200 || v.Speed <= 0 {
			continue
		}
		c.mu.Lock()
		c.data.Speed[r.service+"/"+n.ProbeID] = mediaSample{At: now, Speed: v.Speed}
		c.mu.Unlock()
	}
}
func (s *Server) smartQuality(r aiRoute, n mihomo.ProxyHealth, now time.Time) mediaSample {
	v := s.mediaQuality(r.service, n, now.Unix())
	if !mediaService(r.service) {
		return v
	}
	var count, ok, measured int
	var sum int64
	for _, d := range s.smart.trend.Days {
		if d.ID != n.ProbeID || d.Service != r.service || d.Day < dayOf(now).AddDate(0, 0, -6).Unix() {
			continue
		}
		count += d.Samples
		ok += d.OK
		sum += d.Sum
		measured += d.Measured
	}
	if count > 0 {
		v.Score += 40 * ok / count
	}
	if measured > 0 {
		v.Score += max(0, 20-int(sum/int64(measured))/200)
	}
	return v
}
func (s *Server) reportMedia(name string, r aiRoute, now time.Time) map[string]mediaSample {
	out := map[string]mediaSample{}
	if !mediaService(name) {
		return nil
	}
	for _, d := range s.smart.trend.Days {
		if d.Service != name {
			continue
		}
		if _, seen := out[d.ID]; seen {
			continue
		}
		out[d.ID] = s.smartQuality(r, mihomo.ProxyHealth{Name: d.Name, Provider: d.Provider, ProbeID: d.ID}, now)
	}
	return out
}

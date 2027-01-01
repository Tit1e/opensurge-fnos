package controlapi

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/gateway"
	"open-mihomo-gateway/internal/mihomo"
)

func (b *barkNotifier) aiResult(e aiSwitch) {
	result := map[string]string{"switched": "已切换同地区节点，入口复测通过", "rolled_back": "备用节点复测未通过，已回退", "unconfirmed": "切换结果待核实", "no_candidate": "暂未找到可用备用节点"}[e.State]
	if result != "" {
		reason := "入口故障"
		if e.Reason == "slow" {
			reason = "持续慢响应"
		}
		if e.Reason == "optimize" {
			reason = "主动优选"
		}
		if e.State == "switched" && e.After > 0 && e.Baseline > 0 {
			result += fmt.Sprintf("，%d → %d ms，耗时降低 %.1f%%", e.Baseline, e.After, 100*(1-float64(e.After)/float64(e.Baseline)))
		}
		b.notify("ai", e.Service+"："+reason+"，"+result+"。详情见 AI 健康。")
	}
}

// 从自动操作首次预留开始跟踪，只有两次巡检确认恢复后才发成功消息。
func (b *barkNotifier) recoveryResult(before, after MihomoRecoveryStatus) {
	if before.LastAttempt == nil && after.LastAttempt == nil {
		return
	}
	reason := after.Reason
	if reason == "" {
		reason = before.Reason
	}
	component := map[string]string{gateway.FaultFrontDNS: "DNS 转发服务", gateway.FaultCoreDNS: "内核 DNS", gateway.FaultTUN: "TUN 接口", mihomoFailureProcessMissing: "Mihomo 进程", mihomoFailureControllerRefused: "Mihomo 控制器"}[reason]
	if component == "" {
		return
	}
	switch {
	case after.State == mihomoRecoveryFailed && before.State != mihomoRecoveryFailed:
		b.notify("network", component+"：自动恢复已停止，请检查连通性页面。")
	case before.Attempts > 0 && after.State == mihomoRecoveryIdle && after.Local == "healthy":
		b.notify("network", component+"：本地巡检已恢复正常。")
	case after.Error == "restart rate limited" && before.Error != after.Error:
		b.notify("network", component+"：已达到自动重启上限，暂缓重试。")
	}
}

type subscriptionWatch struct {
	bad, good int
	alerted   bool
}

func (w *subscriptionWatch) sample(b *barkNotifier, name string, bad bool) {
	if bad {
		w.good = 0
		w.bad++
		if w.bad >= 3 && !w.alerted {
			w.alerted = true
			b.notify("subscriptions", name+"：订阅超过两个更新周期未刷新或节点为空，请检查 Sub-Store。")
		}
		return
	}
	w.bad = 0
	w.good++
	if w.good >= 2 && w.alerted {
		w.alerted = false
		b.notify("subscriptions", name+"：订阅更新已恢复，节点列表非空。")
	}
}

// 只读内核更新时间，不重复请求机场，也不将缓存仍有节点当成更新成功。
func (s *Server) subscriptionSamples(ctx context.Context, now time.Time) map[string]bool {
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		return nil
	}
	state, err := s.gatewayStatus(ctx, cfg)
	if err != nil || state.RuntimeState != "active" || state.StopRequested || !strings.HasPrefix(state.Mihomo, "running") || state.MihomoError != "" {
		return nil
	}
	data, err := os.ReadFile(cfg.Mihomo.Config)
	if err != nil {
		return nil
	}
	snapshot, err := mihomo.FetchProviders(ctx, cfg)
	if err != nil {
		return nil
	}
	return providerFreshness(data, snapshot, now)
}

func providerFreshness(data []byte, snapshot mihomo.ProvidersSnapshot, now time.Time) map[string]bool {
	var doc struct {
		Providers map[string]struct {
			Interval int    `yaml:"interval"`
			Type     string `yaml:"type"`
		} `yaml:"proxy-providers"`
	}
	if yaml.Unmarshal(data, &doc) != nil {
		return nil
	}
	out := map[string]bool{}
	for _, name := range []string{"stash", "qsm"} {
		spec := doc.Providers[name]
		if spec.Type == "http" && spec.Interval > 0 {
			out[name] = true
		}
	}
	for _, v := range snapshot.ProxyProviders {
		spec := doc.Providers[v.Name]
		if _, wanted := out[v.Name]; !wanted {
			continue
		}
		updated, err := time.Parse(time.RFC3339Nano, v.UpdatedAt)
		if err != nil && v.ProxyCount > 0 {
			delete(out, v.Name)
			continue
		}
		out[v.Name] = v.ProxyCount == 0 || now.Sub(updated) > 2*time.Duration(spec.Interval)*time.Second
	}
	return out
}

func (s *Server) monitorSubscriptions(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	watch := map[string]*subscriptionWatch{"stash": {}, "qsm": {}}
	generation := -1
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			b := s.bark
			b.mu.Lock()
			enabled := b.allowed("subscriptions")
			current := b.generation
			b.mu.Unlock()
			if !enabled {
				continue
			}
			if generation != current {
				for _, w := range watch {
					*w = subscriptionWatch{}
				}
				generation = current
			}
			probe, cancel := context.WithTimeout(ctx, 8*time.Second)
			samples := s.subscriptionSamples(probe, now)
			cancel()
			for name, w := range watch {
				if bad, ok := samples[name]; ok {
					w.sample(b, name, bad)
				} else {
					w.good = 0
					w.bad = 0
				}
			}
		}
	}
}

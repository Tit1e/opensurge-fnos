package tunnel

import C "github.com/metacubex/mihomo/constant"

// 仅模拟无设备身份的 TUN 域名匹配。跳过计数包装器，不解析地址、查询进程或拨号。
func PreviewDomain(host string) map[string]any {
	configMux.RLock()
	defer configMux.RUnlock()
	if mode != Rule {
		policy := "DIRECT"
		if mode == Global {
			policy = "GLOBAL"
		}
		return map[string]any{"kind": mode.String(), "policy": policy}
	}
	meta := &C.Metadata{Host: host, NetWork: C.TCP, Type: C.TUN, DstPort: 443}
	for i, rule := range rules {
		if w, ok := rule.(C.RuleWrapper); ok {
			if w.IsDisabled() {
				continue
			}
			rule = w.Unwrap()
		}
		if rule.RuleType() == C.SubRules {
			return nil
		}
		matched, name := matchWithAds(rule, meta, C.RuleMatchHelper{}, true)
		if !matched {
			continue
		}
		proxy := proxies[name]
		if proxy == nil || proxy.Type() == C.Pass {
			continue
		}
		if proxy.Type() == C.Rematch {
			return nil
		}
		return map[string]any{"position": i + 1, "kind": rule.RuleType().String(), "payload": rule.Payload(), "policy": name}
	}
	return map[string]any{"kind": "default", "policy": "DIRECT"}
}

package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"open-mihomo-gateway/internal/config"

	"gopkg.in/yaml.v3"
)

var SmartServices = []string{"选择代理", "常用代理", "AI", MediaGroup, "Netflix"}
var SmartRegions = []string{"自动选择", "JP 日本", "US 美国", "HK 香港"}

func IsSmartSelector(name string) bool {
	for _, service := range SmartServices {
		for _, region := range SmartRegions {
			if name == AISelector(service, region) {
				return true
			}
		}
	}
	return false
}

var AIRegions = []string{"JP 日本", "US 美国", "HK 香港"}

const aiPrefix = "智能切换 · "

func AISelector(service, region string) string { return aiPrefix + service + " · " + region }
func IsAISelector(name string) bool {
	if IsSmartSelector(name) {
		return true
	}
	for _, s := range []string{"GPT", "Claude", "Antigravity"} {
		for _, r := range AIRegions {
			if name == AISelector(s, r) {
				return true
			}
		}
	}
	return false
}

// 只给已引用地区组的服务追加独立选择器。首项仍跟随原组；订阅节点消失时也回到同地区。
// 不修改原始 YAML、锚点、地区组或非 AI 选择器。
func appendAISelectors(p *importedProfile) {
	appendScopedSelectors(p, []string{"GPT", "Claude", "Antigravity"}, AIRegions)
}
func appendScopedSelectors(p *importedProfile, services, regions []string) {
	section := p.sections["proxy-groups"]
	if section == nil || section.Kind != yaml.SequenceNode || len(p.inventory.proxyProviderNames) == 0 {
		return
	}
	groups := map[string]*yaml.Node{}
	for _, g := range section.Content {
		if g.Kind != yaml.MappingNode {
			continue
		}
		name, _ := mappingScalar(g, "name")
		groups[name] = g
	}

	for _, service := range services {
		parent := groups[service]
		if parent == nil || parent.Kind != yaml.MappingNode || parent.Anchor != "" {
			continue
		}
		kind, _ := mappingScalar(parent, "type")
		idx := mappingValueIndex(parent, "proxies")
		if kind != "select" || idx < 0 {
			continue
		}
		options := resolveAlias(parent.Content[idx])
		if options == nil || options.Kind != yaml.SequenceNode || options.Anchor != "" && parent.Content[idx] == options {
			continue
		}
		var names []string
		if options.Decode(&names) != nil {
			continue
		}
		for _, region := range regions {
			base := groups[region]
			if base == nil || !slices.Contains(names, region) {
				continue
			}
			var spec struct {
				Type, Filter string
				All          bool `yaml:"include-all"`
				AllProviders bool `yaml:"include-all-providers"`
				Use          []string
				Exclude      string `yaml:"exclude-filter"`
				ExcludeType  string `yaml:"exclude-type"`
			}
			if base.Decode(&spec) != nil || spec.Type != "url-test" || strings.TrimSpace(spec.Filter) == "" {
				continue
			}
			providers := spec.Use
			if spec.All || spec.AllProviders {
				providers = p.inventory.proxyProviderNames
			}
			if len(providers) == 0 {
				continue
			}
			id := AISelector(service, region)
			fields := map[string]any{"name": id, "type": "select", "hidden": true, "proxies": []string{region}, "use": providers, "filter": spec.Filter}
			if spec.Exclude != "" {
				fields["exclude-filter"] = spec.Exclude
			}
			if spec.ExcludeType != "" {
				fields["exclude-type"] = spec.ExcludeType
			}
			var child yaml.Node
			if child.Encode(fields) != nil {
				continue
			}
			section.Content = append(section.Content, &child)
			names = append(names, id)
		}
		if len(names) > len(options.Content) {
			var seq yaml.Node
			if seq.Encode(names) == nil {
				parent.Content[idx] = &seq
			}
		}
	}
}

type AIResult struct {
	Limited   bool   `json:"limited,omitempty"`
	Speed     int64  `json:"speed,omitempty"`
	Code      int    `json:"code"`
	Challenge bool   `json:"challenge"`
	MS        int64  `json:"ms"`
	IP        string `json:"ip,omitempty"`
	Country   string `json:"country,omitempty"`
}

func ProbeAIProvider(ctx context.Context, cfg config.Config, group, target string, node ProxyHealth) (int, bool) {
	r := CheckAIProvider(ctx, cfg, group, target, node)
	return r.Code, r.Challenge
}

// 仅限内核固定目标，独立拨号，不污染 URLTest 历史。
func CheckAIProvider(ctx context.Context, cfg config.Config, group, target string, node ProxyHealth) AIResult {
	if !IsAISelector(group) || node.Provider == "" {
		return AIResult{}
	}
	body, _ := json.Marshal(map[string]string{"target": target, "name": node.Name, "provider": node.Provider})
	req, err := newAPIRequest(ctx, cfg, http.MethodPost, "/proxies/"+url.PathEscape(group)+"/ai-probe", bytes.NewReader(body))
	if err != nil {
		return AIResult{}
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return AIResult{}
	}
	defer resp.Body.Close()
	var result AIResult
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&result) != nil {
		return AIResult{}
	}
	return result
}

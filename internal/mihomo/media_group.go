package mihomo

import (
	"gopkg.in/yaml.v3"
	"slices"
	"strings"
)

const MediaGroup = "海外流媒体"

// 只修改内存中的运行副本，保留原始文件、规则顺序、用户自建同名组和非标准规则。
func appendMediaGroup(p *importedProfile) {
	groups, rules := p.sections["proxy-groups"], p.sections["rules"]
	if groups == nil || rules == nil || groups.Kind != yaml.SequenceNode || rules.Kind != yaml.SequenceNode {
		return
	}
	if _, used := p.inventory.targets[MediaGroup]; used {
		return
	}
	var options []string
	for _, g := range groups.Content {
		name, _ := mappingScalar(g, "name")
		if name == MediaGroup {
			return
		}
		if name != "常用代理" {
			continue
		}
		kind, _ := mappingScalar(g, "type")
		i := mappingValueIndex(g, "proxies")
		if kind != "select" || i < 0 || resolveAlias(g.Content[i]).Decode(&options) != nil {
			return
		}
	}
	if !slices.Contains(options, "自动选择") {
		return
	}
	var updates []int
	for i, line := range rules.Content {
		if line.Kind != yaml.ScalarNode || line.Anchor != "" {
			continue
		}
		v := strings.Split(line.Value, ",")
		if len(v) == 3 && v[0] == "RULE-SET" && v[2] == "常用代理" && slices.Contains([]string{"youtube", "disney", "spotify"}, v[1]) {
			updates = append(updates, i)
		}
	}
	if len(updates) == 0 {
		return
	}
	var body yaml.Node
	if body.Encode(map[string]any{"name": MediaGroup, "type": "select", "proxies": options}) != nil {
		return
	}
	groups.Content = append(groups.Content, &body)
	for _, i := range updates {
		line := *rules.Content[i]
		line.Value = strings.TrimSuffix(line.Value, "常用代理") + MediaGroup
		rules.Content[i] = &line
	}
}

package mihomo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/device"
)

// 只允许刷新已有的广告规则集，不能由调用者指定 URL 或其他 provider。
func AdProvider(ctx context.Context, cfg config.Config, refresh bool) (RuleProvider, error) {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if refresh {
		req, err := newAPIRequest(ctx, cfg, "PUT", "/providers/rules/global-adblock", nil)
		if err != nil {
			return RuleProvider{}, err
		}
		res, err := client.Do(req)
		if err != nil {
			return RuleProvider{}, err
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			return RuleProvider{}, errors.New("refresh failed")
		}
	}
	client.Timeout = 2 * time.Second
	rows, err := fetchRuleProvidersWithClient(ctx, cfg, client)
	if err != nil {
		return RuleProvider{}, err
	}
	for _, p := range rows {
		if p.Name == "global-adblock" && p.RuleCount > 0 {
			return p, nil
		}
	}
	return RuleProvider{}, errors.New("global-adblock unavailable")
}

const adRule = "RULE-SET,global-adblock,REJECT"

var adBase = device.RuleProvider{Name: "global-adblock", Type: "http", Behavior: "domain", Format: "mrs", Interval: 86400, URL: "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo/geosite/category-ads-all.mrs"}

// 仅在最终渲染时补齐入口，保留用户的原始 YAML、既有顺序和缓存身份。
func ensureAdRule(profile *importedProfile, dir string, pre *[]string) error {
	rules := profile.sections["rules"]
	if rules == nil {
		return errors.New("missing rules")
	}
	providers := ensureImportedSection(profile, "rule-providers", yaml.MappingNode, "!!map")
	if mappingValueIndex(providers, adBase.Name) < 0 {
		item := mappingNode(stringNode("type"), stringNode(adBase.Type), stringNode("behavior"), stringNode(adBase.Behavior), stringNode("format"), stringNode(adBase.Format), stringNode("url"), quotedStringNode(adBase.URL), stringNode("path"), quotedStringNode("./ruleset/global-adblock.mrs"), stringNode("interval"), intNode(adBase.Interval))
		added := mappingNode(stringNode(adBase.Name), item)
		if err := rewriteProviderPaths(added, dir, "rule-providers"); err != nil {
			return err
		}
		providers.Content = append(providers.Content, added.Content...)
	}
	for _, r := range rules.Content {
		value, _ := scalarStringValue(r)
		parts := strings.Split(value, ",")
		if len(parts) >= 3 && strings.EqualFold(strings.TrimSpace(parts[0]), "RULE-SET") && strings.TrimSpace(parts[1]) == adBase.Name {
			if strings.TrimSpace(parts[2]) != "REJECT" {
				return errors.New("global-adblock requires REJECT")
			}
			return nil
		}
	}
	*pre = append(*pre, adRule)
	return nil
}

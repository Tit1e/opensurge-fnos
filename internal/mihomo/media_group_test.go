package mihomo

import (
	"slices"
	"testing"
)

func TestMediaGroupScope(t *testing.T) {
	p, err := parseImportedProfile([]byte(`proxy-providers:
  lab: {type: file, path: ./lab.yaml}
proxy-groups:
 - {name: 常用代理, type: select, proxies: [自动选择, DIRECT]}
 - {name: 自动选择, type: url-test, include-all: true, filter: JP}
rule-providers:
  youtube: {type: file, behavior: domain, path: ./yt.yaml}
rules:
 - RULE-SET,youtube,常用代理
 - DOMAIN,example.com,常用代理
 - RULE-SET,youtube,DIRECT
 - MATCH,常用代理
`))
	if err != nil {
		t.Fatal(err)
	}
	appendMediaGroup(&p)
	appendMediaGroup(&p)
	appendScopedSelectors(&p, SmartServices, SmartRegions)
	var rules []string
	if err = p.sections["rules"].Decode(&rules); err != nil || !slices.Equal(rules, []string{"RULE-SET,youtube,海外流媒体", "DOMAIN,example.com,常用代理", "RULE-SET,youtube,DIRECT", "MATCH,常用代理"}) {
		t.Fatal(err, rules)
	}
	if len(p.sections["proxy-groups"].Content) != 5 {
		t.Fatal("duplicate group")
	}
}

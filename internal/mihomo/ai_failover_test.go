package mihomo

import (
	"slices"
	"testing"
)

func TestAISelectorsFollowRegionWithoutChangingDefaults(t *testing.T) {
	profile, err := parseImportedProfile([]byte(`proxy-providers:
  lab: {type: file, path: ./lab.yaml}
proxy-groups:
 - {name: GPT, type: select, proxies: [DIRECT, JP 日本, US 美国]}
 - {name: Antigravity, type: select, proxies: [JP 日本]}
 - {name: AI, type: select, proxies: [JP 日本]}
 - {name: JP 日本, type: url-test, include-all: true, filter: 'JP', exclude-filter: 'blocked'}
 - {name: US 美国, type: url-test, include-all: true}
rules:
 - MATCH,GPT
`))
	if err != nil {
		t.Fatal(err)
	}
	appendAISelectors(&profile)
	var groups []struct {
		Name, Type, Filter string
		Proxies, Use       []string
		Exclude            string `yaml:"exclude-filter"`
	}
	if err := profile.sections["proxy-groups"].Decode(&groups); err != nil {
		t.Fatal(err)
	}
	if len(groups) != 7 || !slices.Equal(groups[0].Proxies, []string{"DIRECT", "JP 日本", "US 美国", AISelector("GPT", "JP 日本")}) || len(groups[2].Proxies) != 1 {
		t.Fatalf("groups %+v", groups)
	}
	for i, service := range []string{"GPT", "Antigravity"} {
		g := groups[i+5]
		if g.Name != AISelector(service, "JP 日本") || g.Type != "select" || g.Filter != "JP" || g.Exclude != "blocked" || !slices.Equal(g.Proxies, []string{"JP 日本"}) || !slices.Equal(g.Use, []string{"lab"}) {
			t.Fatalf("generated %+v", g)
		}
	}
}

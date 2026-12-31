package mihomo

import (
	"open-mihomo-gateway/internal/config"
	"strings"
	"testing"
)

func TestAdRuleMigration(t *testing.T) {
	t.Setenv("OPENSURGE_AD_DIR", t.TempDir())
	cfg := config.Default()
	cfg.Mihomo.Profile = "/etc/opensurge/data/test.yaml"
	for _, existing := range []bool{false, true} {
		yaml := "rules:\n  - DOMAIN,api.example.org,DIRECT\n  - MATCH,DIRECT\n"
		if existing {
			yaml = "rule-providers:\n  global-adblock: {type: inline, behavior: domain, payload: ['+.example.org']}\nrules:\n  - DOMAIN,api.example.org,DIRECT\n  - RULE-SET,global-adblock,REJECT\n  - MATCH,DIRECT\n"
		}
		profile, err := parseImportedProfile([]byte(yaml))
		if err != nil {
			t.Fatal(err)
		}
		result, err := composeImportedPolicySections(cfg, &profile, policySections{}, localRoutingGeneratedPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(result, adRule) != 1 || strings.Count(result, "global-adblock:") != 1 || existing != (strings.Index(result, adRule) > strings.Index(result, "api.example.org")) {
			t.Fatal(result)
		}
		if !existing && !strings.Contains(result, "global-adblock.opensurge-66ba51a5e1d3a75fcf8bd1ff07a046c3.mrs") {
			t.Fatal(result)
		}
	}
	result, err := renderPolicySections(cfg, nil)
	if err != nil || strings.Count(result, adRule) != 1 {
		t.Fatal(result, err)
	}
}

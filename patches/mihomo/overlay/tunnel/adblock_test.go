package tunnel

import (
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/rules/wrapper"
	"net/netip"
	"testing"
	"time"
)

type adFixture struct{ C.Rule }

func (adFixture) RuleType() C.RuleType { return C.RuleSet }
func (adFixture) Adapter() string      { return "REJECT" }
func (adFixture) Payload() string      { return "global-adblock" }
func (adFixture) Match(m *C.Metadata, _ C.RuleMatchHelper) (bool, string) {
	return m.Host == "ad.example.org", "REJECT"
}
func TestOpenSurgeAdBlockPolicy(t *testing.T) {
	old := adDir
	adDir = t.TempDir()
	defer func() { adDir = old; activeAds.Store(nil) }()
	historyAds = adHistory{Days: map[string]uint64{}}
	p := &adPolicy{Enabled: true, Sources: []string{"global-adblock"}, Devices: map[string]string{}, Entries: []adEntry{{Domain: "bad.example", Suffix: true}, {Domain: "allow.bad.example", Allow: true}, {Domain: "expired.example", Until: 1}}}
	p.compile()
	activeAds.Store(p)
	rule := wrapper.NewRuleWrapper(adFixture{})
	m := &C.Metadata{SrcIP: netip.MustParseAddr("192.168.1.2")}
	check := func(host string, preview, want bool) {
		t.Helper()
		m.Host = host
		var r C.Rule = rule
		if preview {
			r = rule.Unwrap()
		}
		ok, _ := matchWithAds(r, m, C.RuleMatchHelper{}, preview)
		if ok != want {
			t.Fatal(host, ok)
		}
	}
	check("ad.example.org", true, true)
	check("bad.example", true, true)
	if rule.HitCount() != 0 || len(historyAds.Recent) != 0 {
		t.Fatal("history")
	}
	check("ad.example.org", false, true)
	check("www.bad.example", false, true)
	check("notbad.example", false, false)
	check("allow.bad.example", false, false)
	check("expired.example", false, false)
	p.Devices["192.168.1.2"] = "off"
	check("ad.example.org", false, false)
	p.Enabled = false
	p.Devices["192.168.1.2"] = "on"
	check("ad.example.org", false, true)
	p.Pause = time.Now().Unix() + 10
	check("ad.example.org", false, false)
	p.Pause = 1
	check("ad.example.org", false, true)
	if len(historyAds.Recent) != 4 {
		t.Fatal(len(historyAds.Recent))
	}
}

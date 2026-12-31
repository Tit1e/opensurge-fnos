package tunnel

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/mihomo/component/trie"
	C "github.com/metacubex/mihomo/constant"
)

// 只在飞牛容器启用。策略和规则缓存用原子替换，流量路径只读不可变快照。
var adDir = os.Getenv("OPENSURGE_AD_DIR")
var activeAds atomic.Pointer[adPolicy]

type adEntry struct {
	Domain                  string
	Suffix, Allow, Disabled bool
	Until                   int64
}
type adPolicy struct {
	Enabled       bool
	Pause         int64
	Feed          string
	Sources       []string
	Devices       map[string]string
	Entries       []adEntry
	exact, suffix map[string][]adEntry
	lists         map[string]*trie.DomainSet
}

func (p *adPolicy) compile() {
	p.exact = make(map[string][]adEntry)
	p.suffix = make(map[string][]adEntry)
	for _, e := range p.Entries {
		if e.Disabled {
			continue
		}
		m := p.exact
		if e.Suffix {
			m = p.suffix
		}
		m[e.Domain] = append(m[e.Domain], e)
	}
}
func (p *adPolicy) decide(host, ip string, now int64) (bool, string) {
	device := p.Devices[ip]
	if p.Pause > now || device == "off" || (!p.Enabled && device != "on") {
		return false, ""
	}
	blocked := false
	for d := host; d != ""; {
		for _, e := range p.suffix[d] {
			if e.Until > 0 && e.Until <= now {
				continue
			}
			if e.Allow {
				return false, ""
			}
			blocked = true
		}
		_, d, _ = strings.Cut(d, ".")
	}
	for _, e := range p.exact[host] {
		if e.Until > 0 && e.Until <= now {
			continue
		}
		if e.Allow {
			return false, ""
		}
		blocked = true
	}
	if blocked {
		return false, "custom"
	}
	base := false
	for _, id := range p.Sources {
		if id == "global-adblock" {
			base = true
			continue
		}
		if set := p.lists[id]; set != nil && set.Has(host) {
			return false, id
		}
	}
	return base, ""
}

// 保持原有规则顺序。放行只是继续匹配，不强制 DIRECT。模拟查询不计数。
func matchWithAds(rule C.Rule, meta *C.Metadata, helper C.RuleMatchHelper, preview bool) (bool, string) {
	if adDir == "" || rule.RuleType() != C.RuleSet || rule.Payload() != "global-adblock" || rule.Adapter() != "REJECT" {
		return rule.Match(meta, helper)
	}
	if w, ok := rule.(C.RuleWrapper); ok && w.IsDisabled() {
		return false, ""
	}
	p := activeAds.Load()
	if p == nil {
		return rule.Match(meta, helper)
	}
	host := strings.ToLower(strings.TrimSuffix(meta.RuleHost(), "."))
	if host == "" || len(host) > 253 {
		return false, ""
	}
	ip := ""
	if meta.SrcIP.IsValid() {
		ip = meta.SrcIP.Unmap().String()
	}
	now := time.Now()
	base, source := p.decide(host, ip, now.Unix())
	if base {
		if ok, _ := rule.Match(meta, helper); !ok {
			return false, ""
		}
		source = "global-adblock"
	} else if source == "" {
		return false, ""
	} else if !preview {
		if w, ok := rule.(interface{ Hit() }); ok {
			w.Hit()
		}
	}
	if !preview {
		recordAd(adHit{now.Unix(), host, ip, source})
	}
	return true, "REJECT"
}

type adHit struct {
	At     int64  `json:"at"`
	Domain string `json:"domain"`
	IP     string `json:"ip"`
	Source string `json:"source"`
}
type adHistory struct {
	Days   map[string]uint64 `json:"days"`
	Recent []adHit           `json:"recent"`
}

var adMu sync.Mutex
var historyAds adHistory
var adDirty bool

func recordAd(hit adHit) {
	day := time.Unix(hit.At, 0).Format("2006-01-02")
	adMu.Lock()
	defer adMu.Unlock()
	historyAds.Days[day]++
	historyAds.Recent = append(historyAds.Recent, hit)
	if len(historyAds.Recent) > 1000 {
		historyAds.Recent = historyAds.Recent[1:]
	}
	adDirty = true
}
func flushAds(path string) {
	now := time.Now()
	cutoff := now.AddDate(0, 0, -6).Format("2006-01-02")
	adMu.Lock()
	for day := range historyAds.Days {
		if day < cutoff {
			delete(historyAds.Days, day)
			adDirty = true
		}
	}
	for len(historyAds.Recent) > 0 && historyAds.Recent[0].At < now.Unix()-7*86400 {
		historyAds.Recent = historyAds.Recent[1:]
		adDirty = true
	}
	if !adDirty {
		adMu.Unlock()
		return
	}
	h := adHistory{map[string]uint64{}, append([]adHit(nil), historyAds.Recent...)}
	for day, n := range historyAds.Days {
		h.Days[day] = n
	}
	adDirty = false
	adMu.Unlock()
	b, _ := json.Marshal(h)
	f, err := os.CreateTemp(adDir, ".ad-history-*")
	if err == nil {
		defer os.Remove(f.Name())
		_, err = f.Write(b)
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(f.Name(), path)
		}
	}
	if err != nil {
		adMu.Lock()
		adDirty = true
		adMu.Unlock()
	}
}
func (p *adPolicy) listFile(id string) string {
	if id == "custom-feed" {
		id = fmt.Sprintf("custom-%x", sha256.Sum256([]byte(p.Feed)))
	}
	return filepath.Join(adDir, id+".domains")
}
func init() {
	if adDir == "" {
		return
	}
	path := filepath.Join(adDir, "ad-history.json")
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &historyAds)
	}
	if historyAds.Days == nil {
		historyAds.Days = map[string]uint64{}
	}
	var last string
	load := func() {
		p := &adPolicy{Enabled: true, Sources: []string{"global-adblock"}, lists: map[string]*trie.DomainSet{}}
		b, err := os.ReadFile(filepath.Join(adDir, "ad-settings.json"))
		if err == nil {
			if json.Unmarshal(b, p) != nil {
				return
			}
		} else if !os.IsNotExist(err) {
			return
		}
		fingerprint := "settings:" + string(b)
		for _, id := range p.Sources {
			if id == "anti-ad" || id == "adrules" || id == "custom-feed" {
				if st, e := os.Stat(p.listFile(id)); e == nil {
					fingerprint += id + st.ModTime().String()
				}
			}
		}
		if fingerprint == last {
			return
		}
		p.compile()
		for _, id := range p.Sources {
			if id != "anti-ad" && id != "adrules" && id != "custom-feed" {
				continue
			}
			raw, e := os.ReadFile(p.listFile(id))
			if e != nil {
				continue
			}
			var builder trie.DomainSetBuilder
			for _, d := range strings.Split(string(raw), "\n") {
				if d != "" {
					_ = builder.Insert("+." + d)
				}
			}
			if !builder.IsEmpty() {
				p.lists[id] = builder.Build()
			}
		}
		activeAds.Store(p)
		last = fingerprint
	}
	load()
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		for range ticker.C {
			load()
			flushAds(path)
		}
	}()
}

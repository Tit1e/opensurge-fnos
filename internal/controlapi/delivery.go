package controlapi

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
	"open-mihomo-gateway/internal/config"
)

// 密钥仅从宿主机预置文件读取；不允许控制台指定请求地址、重定向或读取正文。
type deliveryConfig struct {
	Host    string            `json:"host"`
	Devices map[string]string `json:"devices"`
}

var deliveryToken = regexp.MustCompile(`^[a-f0-9]{48}$`)
var deliveryHost = regexp.MustCompile(`^([a-z0-9][a-z0-9-]{0,62}\.)+[a-z]{2,24}$`)

func loadDelivery(dir string) (deliveryConfig, string) {
	path := filepath.Join(dir, "delivery.json")
	st, err := os.Lstat(path)
	var d deliveryConfig
	if os.IsNotExist(err) {
		return d, "disabled"
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 4096 {
		return deliveryConfig{}, "invalid_config"
	}
	f, err := os.Open(path)
	if err != nil {
		return deliveryConfig{}, "invalid_config"
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) {
		return deliveryConfig{}, "invalid_config"
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &d) != nil || len(d.Host) > 253 || !deliveryHost.MatchString(d.Host) ||
		len(d.Devices) != 2 || d.Devices["iphone"] == d.Devices["mac"] ||
		!deliveryToken.MatchString(d.Devices["iphone"]) || !deliveryToken.MatchString(d.Devices["mac"]) {
		return deliveryConfig{}, "invalid_config"
	}
	return d, "ok"
}

type checkItem struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	At       int64  `json:"at"`
	Count    int    `json:"count,omitempty"`
	Code     int    `json:"code,omitempty"`
	MS       int64  `json:"ms,omitempty"`
	Route    string `json:"route,omitempty"`
	Expiry   int64  `json:"expiry,omitempty"`
	Failures int    `json:"failures,omitempty"`
}
type downloadResult struct {
	checkItem
	data []byte
	sum  [32]byte
}
type checkClient struct{ client *http.Client }

func newCheckClient() checkClient {
	return checkClient{&http.Client{
		Timeout:       9 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c checkClient) read(ctx context.Context, id, endpoint string) downloadResult {
	start := time.Now()
	v := downloadResult{checkItem: checkItem{ID: id, At: start.Unix(), State: "unavailable"}}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return v
	}
	req.Header.Set("User-Agent", "Stash/3.0")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := c.client.Do(req)
	v.MS = max(1, time.Since(start).Milliseconds())
	if err != nil {
		v.State = connectivityErrorStatus(err)
		return v
	}
	defer resp.Body.Close()
	v.Code = resp.StatusCode
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		v.Expiry = resp.TLS.PeerCertificates[0].NotAfter.Unix()
	}
	if v.Code != 200 {
		v.State = "http_error"
		return v
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || len(data) == 0 {
		v.State = "bad_body"
		return v
	}
	v.data = data
	v.State = "ok"
	return v
}

func (v *downloadResult) nodes() {
	if v.State != "ok" {
		return
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if yaml.Unmarshal(v.data, &doc) != nil || len(doc.Proxies) == 0 {
		v.State = "bad_body"
		return
	}
	for _, x := range doc.Proxies {
		for _, k := range []string{"name", "server", "type"} {
			s, ok := x[k].(string)
			if !ok || strings.TrimSpace(s) == "" {
				v.State = "bad_body"
				return
			}
		}
		port, err := strconv.Atoi(fmt.Sprint(x["port"]))
		if err != nil || port < 1 || port > 65535 {
			v.State = "bad_body"
			return
		}
	}
	data, err := json.Marshal(doc.Proxies)
	if err != nil {
		v.State = "bad_body"
		return
	}
	v.Count = len(doc.Proxies)
	v.sum = sha256.Sum256(data)
}

func localLinks(data []byte) map[string]string {
	var doc struct {
		Providers map[string]struct {
			URL string `yaml:"url"`
		} `yaml:"proxy-providers"`
	}
	if yaml.Unmarshal(data, &doc) != nil {
		return nil
	}
	out := map[string]string{}
	for key, name := range map[string]string{"stash": "source", "qsm": "qsm"} {
		raw := doc.Providers[key].URL
		v, err := url.Parse(raw)
		if err == nil && v.Scheme == "http" && v.Host == "127.0.0.1:38324" && v.User == nil && v.Path == "/share/sub/"+name && v.RawPath == "" && v.Fragment == "" && validShareQuery(v.RawQuery) {
			out[key] = raw
		}
	}
	return out
}

func (v *downloadResult) validateMain(prefix string) {
	if v.State != "ok" {
		return
	}
	var doc struct {
		Providers map[string]struct {
			URL string `yaml:"url"`
		} `yaml:"proxy-providers"`
		Rules []string `yaml:"rules"`
	}
	if yaml.Unmarshal(v.data, &doc) != nil || len(doc.Rules) == 0 || len(doc.Providers) != 2 || doc.Providers["stash"].URL != prefix+"stash.yaml" || doc.Providers["qsm"].URL != prefix+"qsm.yaml" {
		v.State = "bad_config"
	}
}

func (c checkClient) delivery(ctx context.Context, d deliveryConfig, links map[string]string, deep, compare bool) []checkItem {
	ready := c.read(ctx, "tunnel", "http://127.0.0.1:38327/ready")
	if ready.Code == 503 {
		ready.State = "disconnected"
	}
	if ready.State == "ok" {
		var r struct {
			Connections int `json:"readyConnections"`
		}
		if json.Unmarshal(ready.data, &r) != nil {
			ready.State = "bad_body"
		} else if r.Connections <= 0 {
			ready.State = "disconnected"
		} else {
			ready.Count = r.Connections
		}
	}
	out := []checkItem{ready.checkItem}
	var mu sync.Mutex
	var wg sync.WaitGroup
	local := map[string]downloadResult{}
	public := map[string]downloadResult{}
	slots := make(chan struct{}, 3)
	add := func(id, endpoint string, nodes bool, prefix string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			res := c.read(ctx, id, endpoint)
			if nodes {
				res.nodes()
			} else {
				res.validateMain(prefix)
			}
			res.data = nil
			mu.Lock()
			defer mu.Unlock()
			if strings.HasPrefix(id, "local.") {
				local[strings.TrimPrefix(id, "local.")] = res
			} else {
				public[id] = res
			}
		}()
	}
	for _, name := range []string{"stash", "qsm"} {
		if endpoint := links[name]; endpoint != "" {
			add("local."+name, endpoint, true, "")
		}
	}
	for device, key := range d.Devices {
		prefix := "https://" + d.Host + "/v1/" + key + "/"
		add(device+".config", prefix+"config-all.yaml", false, prefix)
		if deep {
			for _, n := range []string{"stash", "qsm"} {
				add(device+"."+n, prefix+n+".yaml", true, "")
			}
		}
	}
	wg.Wait()
	now := time.Now().Unix()
	for _, n := range []string{"stash", "qsm"} {
		v, ok := local[n]
		if !ok {
			out = append(out, checkItem{ID: "local." + n, State: "invalid_link", At: now})
		} else {
			out = append(out, v.checkItem)
		}
	}
	for _, device := range []string{"iphone", "mac"} {
		for _, n := range []string{"config", "stash", "qsm"} {
			v, ok := public[device+"."+n]
			if !ok {
				continue
			}
			out = append(out, v.checkItem)
			if n == "config" && device == "iphone" {
				cert := checkItem{ID: "certificate", At: now, Expiry: v.Expiry, State: "unknown"}
				if v.Expiry > 0 {
					cert.State = "ok"
					if v.Expiry-now < 7*86400 {
						cert.State = "expiring"
					}
				} else if v.State == "tls_error" {
					cert.State = v.State
				}
				out = append(out, cert)
			}
			if compare && n != "config" {
				same := checkItem{ID: device + ".compare." + n, At: now, State: "unknown"}
				if v.State == "ok" && local[n].State == "ok" {
					same.State = "ok"
					if v.sum != local[n].sum {
						same.State = "different"
					}
				}
				out = append(out, same)
			}
		}
	}
	return out
}

func (s *Server) deliveryLinks() map[string]string {
	cfg, err := config.LoadRuntime(s.configPath)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(cfg.Mihomo.Config)
	if err != nil {
		return nil
	}
	return localLinks(data)
}

func checkSummary(id string) string {
	parts := strings.Split(id, ".")
	if len(parts) == 1 && id == "local" {
		return "Sub-Store"
	}
	switch parts[0] {
	case "settings":
		return "订阅监控配置"
	case "tunnel":
		return "Cloudflare Tunnel 连接"
	case "certificate":
		return "公网 HTTPS 证书"
	case "local":
		return "本地 Sub-Store · " + parts[1]
	}
	return fmt.Sprintf("外网订阅 %s · %s", parts[0], strings.Join(parts[1:], " / "))
}

func validShareQuery(raw string) bool {
	q, err := url.ParseQuery(raw)
	if err != nil || !deliveryToken.MatchString(q.Get("token")) || q.Get("target") != "ClashMeta" || q.Get("noFlow") != "true" {
		return false
	}
	for key, values := range q {
		if len(values) != 1 {
			return false
		}
		switch key {
		case "token", "target", "noFlow":
		case "v":
			if values[0] != "3" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"open-mihomo-gateway/internal/config"
)

type RoutePreview struct {
	Position int    `json:"position,omitempty"`
	Kind     string `json:"kind"`
	Payload  string `json:"payload,omitempty"`
	Policy   string `json:"policy"`
}

func readRouting(ctx context.Context, cfg config.Config, method, path string, body io.Reader, out any) error {
	req, err := newAPIRequest(ctx, cfg, method, path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("routing information unavailable")
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

func PreviewDomain(ctx context.Context, cfg config.Config, host string) (*RoutePreview, error) {
	data, _ := json.Marshal(map[string]string{"host": host})
	var out *RoutePreview
	err := readRouting(ctx, cfg, "POST", "/rules/preview", bytes.NewReader(data), &out)
	return out, err
}

type AdStats struct {
	Hits     uint64 `json:"hits"`
	Disabled bool   `json:"disabled"`
}

func ReadAdStats(ctx context.Context, cfg config.Config) *AdStats {
	var out struct {
		Rules []struct {
			Type, Payload, Proxy string
			Extra                *struct {
				HitCount uint64
				Disabled bool
			}
		}
	}
	if readRouting(ctx, cfg, "GET", "/rules", nil, &out) != nil {
		return nil
	}
	for _, r := range out.Rules {
		if r.Type == "RuleSet" && r.Payload == "global-adblock" && r.Proxy == "REJECT" && r.Extra != nil {
			return &AdStats{r.Extra.HitCount, r.Extra.Disabled}
		}
	}
	return nil
}

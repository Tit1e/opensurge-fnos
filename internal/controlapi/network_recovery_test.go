package controlapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/gateway"
)

type networkRunnerTest struct {
	countingActionRunner
	actions []string
}

func (r *networkRunnerTest) Run(ctx context.Context, action, path string) error {
	r.actions = append(r.actions, action)
	return r.countingActionRunner.Run(ctx, action, path)
}

func TestLocalNetworkRecoveryDispatch(t *testing.T) {
	for _, fault := range []string{gateway.FaultCoreDNS, gateway.FaultFrontDNS, gateway.FaultTUN} {
		t.Run(fault, func(t *testing.T) {
			s := newTestServer(t)
			data, err := os.ReadFile(s.configPath)
			if err != nil {
				t.Fatal(err)
			}
			cfg := strings.NewReplacer("same_wifi_dhcp", "same_lan", "enabled: true", "enabled: false").Replace(string(data))
			if err = os.WriteFile(s.configPath, []byte(cfg), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = config.LoadRuntime(s.configPath); err != nil {
				t.Fatal(err)
			}
			r := &networkRunnerTest{}
			s.runner = r
			now := time.Now()
			status := gateway.Status{RuntimeState: "active", RuntimeStartedAt: now, Gateway: "running", TUN: "ready", Mihomo: "running"}
			s.gatewayStatus = func(context.Context, config.Config) (gateway.Status, error) { return status, nil }
			reason := fault
			var probeErr error
			c := s.mihomoRecovery
			c.now = func() time.Time { return now }
			c.checkLocal = func(context.Context, config.Config, gateway.Status) (string, error) { return reason, probeErr }
			poll := func() {
				now = now.Add(5 * time.Second)
				s.evaluateMihomoRecovery(t.Context())
				s.lifecycleMu.Lock()
				s.lifecycleMu.Unlock()
			}
			poll()
			poll()
			probeErr = errors.New("unknown")
			poll()
			probeErr = nil
			poll()
			poll()
			if len(r.actions) != 0 || c.snapshot().Checks != 2 {
				t.Fatalf("stale failures counted %+v", c.snapshot())
			}
			poll()
			want := "restart-mihomo"
			if fault == gateway.FaultFrontDNS {
				want = "restart-dns"
			}
			if len(r.actions) != 1 || r.actions[0] != want {
				t.Fatalf("actions: %v", r.actions)
			}
			reason = ""
			poll()
			if c.snapshot().Attempts != 1 {
				t.Fatal("single success reset budget")
			}
			poll()
			if c.snapshot().State != "idle" || c.snapshot().Attempts != 0 || c.snapshot().LastReason != fault {
				t.Fatalf("%+v", c.snapshot())
			}
			if err = s.store.SaveGatewayDesired(false); err != nil {
				t.Fatal(err)
			}
			reason = fault
			for range 4 {
				poll()
			}
			if len(r.actions) != 1 {
				t.Fatal("manual stop ignored")
			}
		})
	}
}

func TestNetworkRollingLimit(t *testing.T) {
	store := NewStore(t.TempDir())
	now := time.Now()
	makeController := func() *mihomoRecoveryController {
		c := newMihomoRecoveryController(store)
		c.now = func() time.Time { return now }
		c.checkLocal = gateway.LocalNetworkFault
		return c
	}
	for range 3 {
		c := makeController()
		if !c.beginIfDue(mihomoFailureProcessMissing) {
			t.Fatal("unexpected refusal")
		}
		c.finish(nil)
		c.observeHealthy()
		c.observeHealthy()
		now = now.Add(time.Minute)
	}
	c := makeController()
	if c.beginIfDue(mihomoFailureProcessMissing) || c.snapshot().RetryAfter == nil {
		t.Fatal("restart storm not limited")
	}
	now = now.Add(27 * time.Minute)
	if !c.beginIfDue(mihomoFailureProcessMissing) {
		t.Fatal("window did not expire")
	}
	if err := os.WriteFile(filepath.Join(store.Dir(), "network-restarts.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	c = makeController()
	if c.beginIfDue(mihomoFailureProcessMissing) || c.snapshot().State != "failed" {
		t.Fatal("ignored unreadable limit")
	}
}

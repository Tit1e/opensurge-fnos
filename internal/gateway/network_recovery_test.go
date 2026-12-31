package gateway

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/dhcp"
	"open-mihomo-gateway/internal/mihomo"
	"open-mihomo-gateway/internal/runtime"
)

func TestLocalFaultAttribution(t *testing.T) {
	p := mihomo.RuntimeDNSProbe{Core: "core", Front: "front"}
	for _, tc := range []struct {
		core, front error
		reason      string
		unknown     bool
	}{
		{nil, nil, "", false}, {syscall.ECONNREFUSED, os.ErrDeadlineExceeded, FaultCoreDNS, false}, {nil, os.ErrDeadlineExceeded, FaultFrontDNS, false}, {nil, syscall.ECONNREFUSED, FaultFrontDNS, false}, {syscall.EACCES, nil, "", true}, {nil, errors.New("bad packet"), "", true},
	} {
		got, err := dnsFault(t.Context(), p, func(_ context.Context, address string) error {
			if address == p.Core {
				return tc.core
			}
			if tc.core != nil {
				t.Fatal("queried frontend after failed core check")
			}
			return tc.front
		})
		if got != tc.reason || (err != nil) != tc.unknown {
			t.Fatalf("%+v: %q %v", tc, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if why, err := dnsFault(ctx, p, func(context.Context, string) error { return os.ErrDeadlineExceeded }); why != "" || !errors.Is(err, context.Canceled) {
		t.Fatal("cancel treated as failure")
	}
	devs := []net.Interface{{Name: "tun1", Flags: net.FlagUp}, {Name: "tun2"}}
	if !tunPresent(devs, "tun1") || tunPresent(devs, "tun2") || tunPresent(devs, "missing") {
		t.Fatal("interface check")
	}
}

func TestDNSRepairOwnershipAndScope(t *testing.T) {
	for _, mode := range []string{"crash", "hung", "healthy", "pid_reuse", "drift", "wrong_boot", "stop", "stale", "core_failure", "dhcp", "save_error", "not_ready"} {
		t.Run(mode, func(t *testing.T) {
			cfg := gatewayTestConfig()
			cfg.Gateway.Mode = config.GatewayModeSameLAN
			cfg.DHCP.Enabled = false
			cfg.Runtime.Dir = t.TempDir()
			cfg.Mihomo.Config = filepath.Join(cfg.Runtime.Dir, "mihomo.yaml")
			m := New(cfg)
			if err := runtime.Ensure(m.paths); err != nil {
				t.Fatal(err)
			}
			if err := dhcp.New(cfg, m.paths).WriteConfig(); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(m.paths.DNSMasqLog, []byte("old log"), 0600); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			state := runtime.State{BootSessionID: "this", StartedAt: now, PIDMihomo: 20, MihomoProcessFingerprint: "pid-20-start", PIDDNSMasq: 30, DNSMasqProcessFingerprint: "pid-30-start", PFAnchorLoaded: true}
			svc := &fakeDHCP{startPID: 40}
			m.deps.geteuid = func() int { return 0 }
			m.deps.newDHCP = func(config.Config, runtime.Paths) dhcpService { return svc }
			m.deps.currentBoot = func() (runtime.BootSession, error) { return runtime.BootSession{ID: "this"}, nil }
			m.deps.processMatches = fakeProcessMatches
			m.deps.processFingerprint = func(pid int) (string, error) {
				if mode == "crash" && pid == 30 {
					return "", nil
				}
				return fakeProcessFingerprint(pid)
			}
			m.deps.loadState = func(string) (runtime.State, bool, error) { return state, true, nil }
			m.deps.saveState = func(_ string, next runtime.State) error {
				if mode == "save_error" && next.PIDDNSMasq == 40 {
					return errors.New("full")
				}
				state = next
				return nil
			}
			switch mode {
			case "wrong_boot":
				state.BootSessionID = "last"
			case "pid_reuse":
				state.DNSMasqProcessFingerprint = "another"
			case "drift":
				m.cfg.DNS.Port++
			case "dhcp":
				m.cfg.DHCP.Enabled = true
			case "stop":
				state.StopRequested = true
			case "stale":
				now = now.Add(time.Second)
			}
			probe := mihomo.RuntimeDNSProbe{Core: "core", Front: "front"}
			check := func(_ context.Context, address string) error {
				if mode == "core_failure" || (address == "front" && mode != "healthy" && (!svc.startCalled || mode == "not_ready")) {
					return syscall.ECONNREFUSED
				}
				return nil
			}
			err := m.restartFrontDNS(WithExpectedRuntimeStart(t.Context(), now), probe, check)
			if state.PIDMihomo != 20 || !state.PFAnchorLoaded {
				t.Fatal("changed unrelated state")
			}
			switch mode {
			case "hung", "crash", "not_ready":
				if (err != nil) != (mode == "not_ready") || state.PIDDNSMasq != 40 || state.DNSMasqProcessFingerprint != "pid-40-start" || !svc.startCalled || svc.stopCalled != (mode == "hung" || mode == "not_ready") {
					t.Fatalf("%v %+v %+v", err, state, svc)
				}
				files, _ := filepath.Glob(filepath.Join(m.paths.LogDir, "dnsmasq-before-restart-*.log"))
				if len(files) != 1 {
					t.Fatal("old DNS log lost")
				}
			case "save_error":
				if err == nil || !svc.stopCalled || !svc.startCalled || state.PIDDNSMasq != 0 {
					t.Fatalf("save failure: %v %+v", err, svc)
				}
			default:
				if (err == nil) != (mode == "healthy") || svc.stopCalled || svc.startCalled {
					t.Fatalf("unexpected repair: %v %+v", err, svc)
				}
			}
		})
	}
}

package gateway

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/dhcp"
	"open-mihomo-gateway/internal/mihomo"
	"open-mihomo-gateway/internal/process"
	"open-mihomo-gateway/internal/runtime"
)

// 仅在无外部网络的临时容器内运行；进程和配置都由该测试创建。
func TestIsolatedDNSRecovery(t *testing.T) {
	if os.Getenv("OPENSURGE_ISOLATED_DNS_TEST") != "1" {
		t.Skip("requires isolated fnOS runtime image")
	}
	ifaces, err := net.Interfaces()
	if err != nil || len(ifaces) != 1 || ifaces[0].Name != "lo" {
		t.Fatal("expected loopback-only network namespace")
	}
	cfg := config.Default()
	cfg.Gateway.Mode = config.GatewayModeSameLAN
	cfg.Gateway.Interface = "lo"
	cfg.Gateway.UpstreamInterface = "lo"
	cfg.Gateway.LANIP = "127.0.0.1"
	cfg.DNS.Listen = cfg.Gateway.LANIP
	cfg.DNS.Port = 15353
	cfg.DHCP.Enabled = false
	cfg.Transparent.Mode = "off"
	cfg.Runtime.Dir = t.TempDir()
	cfg.Mihomo.Config = filepath.Join(cfg.Runtime.Dir, "mihomo.yaml")
	cfg.Mihomo.Binary = "/usr/local/bin/mihomo"
	cfg.DHCP.Binary = "/usr/sbin/dnsmasq"
	paths := runtime.NewPaths(cfg)
	if err := runtime.Ensure(paths); err != nil {
		t.Fatal(err)
	}
	core := mihomo.New(cfg, paths)
	if err := core.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	probe, err := mihomo.LoadRuntimeDNSProbe(cfg)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := core.StartContext(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer core.Stop(pid)
	front := dhcp.New(cfg, paths)
	if err = front.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	dns, err := front.Start()
	if err != nil {
		t.Fatal(err)
	}
	boot, err := runtime.CurrentBootSession()
	if err != nil {
		t.Fatal(err)
	}
	state := runtime.State{StartedAt: time.Now(), BootSessionID: boot.ID, PIDMihomo: pid, PIDDNSMasq: dns}
	state.MihomoProcessFingerprint, err = process.Fingerprint(pid)
	if err != nil {
		t.Fatal(err)
	}
	state.DNSMasqProcessFingerprint, err = process.Fingerprint(dns)
	if err != nil {
		t.Fatal(err)
	}
	if err = runtime.SaveState(paths.StateFile, state); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		got, err := LocalNetworkFault(t.Context(), cfg, Status{RuntimeState: "active", RuntimeStartedAt: state.StartedAt})
		if err != nil || got != want {
			t.Fatalf("got %q want %q err %v", got, want, err)
		}
	}
	check("")
	if err = front.Stop(dns); err != nil {
		t.Fatal(err)
	}
	check(FaultFrontDNS)
	ctx, cancel := context.WithTimeout(WithExpectedRuntimeStart(t.Context(), state.StartedAt), 10*time.Second)
	defer cancel()
	m := New(cfg)
	if err = m.withLifecycleLock(func() error { return m.restartFrontDNS(ctx, probe, probe.Check) }); err != nil {
		t.Fatal(err)
	}
	after, ok, err := runtime.LoadState(paths.StateFile)
	if err != nil || !ok || after.PIDDNSMasq == dns || after.PIDDNSMasq <= 0 || after.PIDMihomo != pid || !core.Running(pid) {
		t.Fatalf("invalid replacement: %+v %v", after, err)
	}
	defer front.Stop(after.PIDDNSMasq)
	check("")
	t.Logf("UDP + TCP healthy: DNS PID %d -> %d; core PID %d unchanged", dns, after.PIDDNSMasq, pid)
}

package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"

	"open-mihomo-gateway/internal/config"
	"open-mihomo-gateway/internal/dhcp"
	"open-mihomo-gateway/internal/mihomo"
)

type networkFaultKey struct{}

func WithNetworkFault(ctx context.Context, fault string) context.Context {
	return context.WithValue(ctx, networkFaultKey{}, fault)
}

const (
	FaultFrontDNS = "dns_front"
	FaultCoreDNS  = "dns_core"
	FaultTUN      = "tun_missing"
)

// 仅限飞牛同网段旁路由。配置或本地观测不完整时返回未知，不能据此重启服务。
func LocalNetworkFault(ctx context.Context, cfg config.Config, status Status) (string, error) {
	if cfg.Gateway.Mode != config.GatewayModeSameLAN || cfg.DHCP.Enabled || status.RuntimeState != "active" || status.StopRequested || status.RuntimeStartedAt.IsZero() {
		return "", errors.New("not an active bypass gateway")
	}
	m := New(cfg)
	if err := m.checkLANIP(m.gatewayDeps()); err != nil {
		return "", err
	}
	if cfg.Transparent.TUNEnabled() {
		if status.TUN != "ready" || status.TUNInterface == "" || status.TUNInterface != cfg.Transparent.TUNDevice {
			return "", errors.New("unknown TUN identity")
		}
		devices, err := net.Interfaces()
		if err != nil {
			return "", err
		}
		if !tunPresent(devices, status.TUNInterface) {
			return FaultTUN, nil
		}
	}
	probe, err := mihomo.LoadRuntimeDNSProbe(cfg)
	if err != nil {
		return "", err
	}
	return dnsFault(ctx, probe, probe.Check)
}

func tunPresent(devices []net.Interface, name string) bool {
	for _, dev := range devices {
		if dev.Name == name {
			return dev.Flags&net.FlagUp != 0
		}
	}
	return false
}

func dnsFault(ctx context.Context, p mihomo.RuntimeDNSProbe, check func(context.Context, string) error) (string, error) {
	for _, step := range []struct{ address, reason string }{{p.Core, FaultCoreDNS}, {p.Front, FaultFrontDNS}} {
		err := check(ctx, step.address)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, os.ErrDeadlineExceeded) {
				return step.reason, nil
			}
			return "", err
		}
	}
	return "", nil
}

// 使用与 CLI、配置应用和手动启停相同的跨进程锁，不经由对外的手动动作接口。
func RecoverFrontDNS(ctx context.Context, path string) error {
	return runConfigLifecycle(ctx, path, configLifecycleDeps{loadRuntime: config.LoadRuntime, loadLocked: config.LoadRuntime, runLocked: func(ctx context.Context, cfg config.Config) error {
		m := New(cfg)
		if err := m.checkLANIP(m.gatewayDeps()); err != nil {
			return err
		}
		probe, err := mihomo.LoadRuntimeDNSProbe(cfg)
		if err != nil {
			return err
		}
		return m.restartFrontDNS(ctx, probe, probe.Check)
	}})
}

func (m Manager) restartFrontDNS(ctx context.Context, p mihomo.RuntimeDNSProbe, check func(context.Context, string) error) error {
	deps := m.gatewayDeps()
	cfg := m.cfg
	if deps.geteuid() != 0 || cfg.Gateway.Mode != config.GatewayModeSameLAN || cfg.DHCP.Enabled {
		return errors.New("DNS repair requires a root-managed DNS-only gateway")
	}
	state, exists, err := deps.loadState(m.paths.StateFile)
	if err != nil {
		return err
	}
	start, expected := ExpectedRuntimeStart(ctx)
	boot, err := currentBoot(deps)
	if err != nil || !exists || !expected || start.IsZero() || !start.Equal(state.StartedAt) || state.StopRequested || !state.BelongsToBoot(boot) {
		return errors.New("DNS repair no longer owns active runtime")
	}
	if state.MihomoProcessFingerprint == "" {
		return errors.New("missing engine identity")
	}
	if ok, err := processMatches(deps, state.PIDMihomo, state.MihomoProcessFingerprint); err != nil || !ok {
		return errors.New("engine changed during DNS repair")
	}
	// 已有配置必须与当前 DNS-only 模板一致，避免无意应用挂起修改或启动 DHCP。
	cfg = appliedConfigFromState(cfg, state)
	cfg.DevicePolicy.File = ""
	cfg.DevicePolicy.Bundle = nil
	rendered, err := dhcp.RenderConfig(cfg, m.paths)
	if err != nil {
		return err
	}
	existing, err := os.ReadFile(m.paths.DNSMasqConf)
	if err != nil || string(existing) != rendered {
		return errors.New("applied DNS configuration differs; refusing restart")
	}
	svc := deps.newDHCP(cfg, m.paths)
	if err := svc.Check(); err != nil {
		return err
	}
	fault, err := dnsFault(ctx, p, check)
	if err != nil {
		return err
	}
	if fault == "" {
		return nil
	}
	if fault != FaultFrontDNS {
		return errors.New("core DNS is not ready")
	}
	if state.PIDDNSMasq > 0 {
		if state.DNSMasqProcessFingerprint == "" {
			return errors.New("missing DNS process identity")
		}
		actual, err := processFingerprint(deps, state.PIDDNSMasq)
		if err != nil {
			return err
		}
		if actual != "" && actual != state.DNSMasqProcessFingerprint {
			return errors.New("DNS PID reused; refusing to signal")
		}
		if actual != "" {
			if err := stopTrackedProcess(deps, "dnsmasq", state.PIDDNSMasq, state.DNSMasqProcessFingerprint, svc.Stop); err != nil {
				return err
			}
		}
	}
	state.PIDDNSMasq = 0
	state.DNSMasqProcessFingerprint = ""
	if err := deps.saveState(m.paths.StateFile, state); err != nil {
		return err
	}
	if _, err := archiveServiceLog(m.paths.DNSMasqLog, deps.now()); err != nil {
		return err
	}
	pid, err := svc.Start()
	if err != nil {
		return fmt.Errorf("restart DNS: %w", err)
	}
	identity, err := processFingerprint(deps, pid)
	if err != nil || identity == "" {
		return errors.Join(errors.New("replacement DNS has no verified identity"), err, svc.Stop(pid))
	}
	state.PIDDNSMasq = pid
	state.DNSMasqProcessFingerprint = identity
	if err := deps.saveState(m.paths.StateFile, state); err != nil {
		return errors.Join(err, stopTrackedProcess(deps, "dnsmasq", pid, identity, svc.Stop))
	}
	// 即使就绪检查失败也保留新 PID，让下一轮巡检或手动停止能安全清理。
	if err := check(ctx, p.Front); err != nil {
		return fmt.Errorf("replacement DNS not ready: %w", err)
	}
	return nil
}

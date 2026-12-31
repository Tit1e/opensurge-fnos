package mihomo

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"

	"open-mihomo-gateway/internal/config"
)

// RuntimeDNSProbe 仅对已写入精确 rcode 策略的本地 TXT 名称工作。
// 不查询公共域名，也不能把无效配置、权限错误当成内核故障。
type RuntimeDNSProbe struct{ Core, Front, Name string }

func LoadRuntimeDNSProbe(cfg config.Config) (RuntimeDNSProbe, error) {
	var zero RuntimeDNSProbe
	data, err := os.ReadFile(cfg.Mihomo.Config)
	if err != nil {
		return zero, err
	}
	root, err := decodeSingleYAMLMapping(data)
	if err != nil {
		return zero, err
	}
	name, ok := scalarStringValue(dnsValue(root, dnsProbeKey))
	dns := dnsValue(root, "dns")
	if !ok || !strings.HasPrefix(name, "opensurge-ready-") || !strings.HasSuffix(name, ".invalid") || dns == nil {
		return zero, errors.New("no managed DNS probe")
	}
	policy := dnsValue(dns, "nameserver-policy")
	if policy == nil {
		return zero, errors.New("no managed DNS policy")
	}
	target, ok := scalarStringValue(dnsValue(policy, name))
	listen, _ := scalarStringValue(dnsValue(dns, "listen"))
	enabled := dnsValue(dns, "enable")
	upstream := strings.TrimSpace(cfg.DNS.Upstream)
	if upstream == "" {
		upstream = config.MihomoDNSUpstream
	}
	if !ok || target != "rcode://success" || enabled == nil || enabled.Value != "true" || upstream != config.MihomoDNSUpstream || dnsProbeAddress(listen) != strings.Replace(config.MihomoDNSUpstream, "#", ":", 1) || cfg.DNS.Listen != cfg.Gateway.LANIP {
		return zero, errors.New("DNS probe configuration mismatch")
	}
	return RuntimeDNSProbe{Core: dnsProbeAddress(listen), Front: net.JoinHostPort(cfg.DNS.Listen, strconv.Itoa(cfg.DNS.Port)), Name: name}, nil
}

func (p RuntimeDNSProbe) Check(ctx context.Context, address string) error {
	for _, network := range []string{"udp", "tcp"} {
		if err := queryPreparedDNS(ctx, network, address, p.Name); err != nil {
			return err
		}
	}
	return nil
}

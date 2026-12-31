package mihomo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"open-mihomo-gateway/internal/config"
)

func TestRuntimeDNSProbeUsesOnlyManagedPolicy(t *testing.T) {
	c := config.Default()
	c.Mihomo.Config = filepath.Join(t.TempDir(), "core.yaml")
	c.Gateway.Mode = config.GatewayModeSameLAN
	c.DHCP.Enabled = false
	data, err := RenderConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(c.Mihomo.Config, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(data)
	probe, err := LoadRuntimeDNSProbe(c)
	if err != nil || probe.Front != "192.168.50.1:53" || probe.Core != "127.0.0.1:1053" {
		t.Fatalf("%+v %v", probe, err)
	}
	for _, text := range []string{"dns: {}", strings.ReplaceAll(data, "rcode://success", "1.1.1.1"), strings.ReplaceAll(data, ".invalid", ".example"), strings.ReplaceAll(data, ":1053", ":2053")} {
		write(text)
		if _, err := LoadRuntimeDNSProbe(c); err == nil {
			t.Error("accepted unmanaged probe")
		}
	}
	write(data)
	c.DNS.Upstream = "1.1.1.1"
	if _, err := LoadRuntimeDNSProbe(c); err == nil {
		t.Fatal("would probe external upstream")
	}
}

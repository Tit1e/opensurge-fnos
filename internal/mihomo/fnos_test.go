package mihomo

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"open-mihomo-gateway/internal/config"
)

func TestFnOSConfigRetainsRedirectAndSniffer(t *testing.T) {
	for _, seed := range []string{"../../examples/config.fnos.example.yaml", "../../packaging/fnos/fnos/docker/config.fnos.example.yaml"} {
		cfg, err := config.Load(seed)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Mihomo.SnifferEnabled = true
		cfg.Transparent.MacTUNIPv6 = false
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(config.Render(cfg)), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err = config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.DHCP.Enabled || cfg.LocalSystemDNS.Enabled || cfg.LocalSystemProxy.Enabled || cfg.Gateway.Mode != config.GatewayModeSameLAN || !cfg.Mihomo.SnifferEnabled {
			t.Fatalf("unexpected fnOS profile after save: %s", seed)
		}
		data, err := RenderConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"auto-redirect: true", "inet6-address: []", "sniffer:"} {
			if !strings.Contains(data, key) {
				t.Fatalf("%s missing %q", seed, key)
			}
		}
	}
}

func TestOwnLoopbackListeners(t *testing.T) {
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	listeners := []engineListener{{"controller", "tcp", tcp.Addr().String()}, {"DNS", "udp", udp.LocalAddr().String()}}
	if err := verifyEngineListeners(t.Context(), os.Getpid(), listeners); err != nil {
		t.Fatal(err)
	}
}

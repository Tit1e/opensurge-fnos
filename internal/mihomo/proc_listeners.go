package mihomo

import (
	"encoding/hex"
	"net/netip"
	"strconv"
	"strings"
)

// amd64 和 arm64 的 procfs 地址均按小端 32 位字展示。
func collectProcListeners(protocol, data string, owned, found map[string]bool) {
	for line := range strings.SplitSeq(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || !owned["socket:["+f[9]+"]"] {
			continue
		}
		if (protocol == "tcp" && f[3] != "0A") || (protocol == "udp" && f[3] != "07") {
			continue
		}
		host, portHex, ok := strings.Cut(f[1], ":")
		port, err := strconv.ParseUint(portHex, 16, 16)
		if !ok || err != nil {
			continue
		}
		address, ok := procSocketAddress(host)
		if ok {
			found[protocol+" "+address+":"+strconv.Itoa(int(port))] = true
		}
	}
}

func procSocketAddress(host string) (string, bool) {
	if len(host) != 8 && len(host) != 32 {
		return "", false
	}
	b, err := hex.DecodeString(host)
	if err != nil {
		return "", false
	}
	for i := 0; i < len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	addr, _ := netip.AddrFromSlice(b)
	addr = addr.Unmap()
	if addr.IsUnspecified() {
		return "*", true
	}
	if addr.Is6() {
		return "[" + addr.String() + "]", true
	}
	return addr.String(), true
}

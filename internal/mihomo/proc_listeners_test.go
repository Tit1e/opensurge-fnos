package mihomo

import "testing"

func TestProcListeners(t *testing.T) {
	for _, tc := range []struct{ proto, local, state, inode, want string }{
		{"tcp", "0100007F:2382", "0A", "123", "tcp 127.0.0.1:9090"},
		{"udp", "00000000:041D", "07", "123", "udp *:1053"},
		{"tcp", "00000000000000000000000000000000:1ED2", "0A", "123", "tcp *:7890"},
		{"tcp", "0000000000000000FFFF00000100007F:2382", "0A", "123", "tcp 127.0.0.1:9090"},
		{"tcp", "0100007F:2382", "0A", "124", ""},
		{"tcp", "0100007F:2382", "01", "123", ""},
		{"udp", "0100007F:041D", "01", "123", ""},
		{"udp", "invalid:041D", "07", "123", ""},
	} {
		found := map[string]bool{}
		collectProcListeners(tc.proto, "sl local_address\n0: "+tc.local+" 00000000:0000 "+tc.state+" 0:0 0:0 0 0 0 "+tc.inode+" 2\n", map[string]bool{"socket:[123]": true}, found)
		if tc.want == "" && len(found) != 0 || tc.want != "" && !found[tc.want] {
			t.Errorf("%+v: %v", tc, found)
		}
	}
}

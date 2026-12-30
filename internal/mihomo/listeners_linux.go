package mihomo

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// host 网络下 /proc/<pid>/net 包含整个宿主机的套接字，必须与子进程自己的 fd 取交集。
func verifyEngineListeners(ctx context.Context, pid int, listeners []engineListener) error {
	root := fmt.Sprintf("/proc/%d/", pid)
	fds, err := os.ReadDir(root + "fd")
	if err != nil {
		return err
	}
	owned := map[string]bool{}
	for _, fd := range fds {
		target, err := os.Readlink(root + "fd/" + fd.Name())
		if err == nil && strings.HasPrefix(target, "socket:[") {
			owned[target] = true
		}
	}
	found := map[string]bool{}
	for _, table := range []string{"tcp", "tcp6", "udp", "udp6"} {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := os.ReadFile(root + "net/" + table)
		if os.IsNotExist(err) && strings.HasSuffix(table, "6") {
			continue
		}
		if err != nil {
			return err
		}
		collectProcListeners(table[:3], string(data), owned, found)
	}
	return checkOwnedListeners(pid, listeners, found)
}

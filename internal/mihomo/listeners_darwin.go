package mihomo

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
)

// A successful HTTP or DNS response alone does not prove ownership. In
// particular mihomo uses SO_REUSEADDR for UDP. Only accept listening TCP
// sockets or unconnected UDP endpoints of this exact child process.
func verifyEngineListeners(ctx context.Context, pid int, listeners []engineListener) error {
	output, err := exec.CommandContext(ctx, "lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-i", "-FfPnT").Output()
	if err != nil {
		return fmt.Errorf("verify mihomo PID %d socket ownership: %w", pid, err)
	}
	return checkListenerRecords(pid, listeners, string(output))
}

//go:build !windows

package property

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// killProcessGroupOnCancel runs cmd in its own process group and makes
// cancelling it kill the whole group, including the commands ahoy started.
func killProcessGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// A run that times out also stops the commands ahoy started, so a hung
// command can't outlive its test case.
func TestTimeoutKillsCommandsAhoyStarted(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  hang:
    cmd: sleep 999 & echo $! > sleep.pid; wait
`)

	_, err := runAhoyWithin(2*time.Second, dir, "hang")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want a timeout error, got %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "sleep.pid"))
	if err != nil {
		t.Fatalf("read the sleep command's PID: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse PID %q: %v", data, err)
	}
	// If the assertion below fails, don't leave sleep running.
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !isRunning(t, pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("sleep (PID %d) is still running after ahoy timed out", pid)
}

// isRunning reports whether process pid is alive. A zombie counts as
// stopped: it has been killed but not yet reaped, which on Linux can take a
// while when PID 1 is slow to reap orphans.
func isRunning(t *testing.T, pid int) bool {
	t.Helper()
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		// ps exits non-zero when there's no such process.
		return false
	case err != nil:
		t.Fatalf("check process %d: %v", pid, err)
	}
	return !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

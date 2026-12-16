//go:build !windows

package property

import (
	"context"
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
	if !pidExists(t, pid) {
		return false
	}
	// The PID exists, so ask ps whether it's a zombie.
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		// ps fails when the process was reaped since the check above, which
		// is fine. Any other failure is a broken check, not a pass.
		if !pidExists(t, pid) {
			return false
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Fatalf("check process %d with ps: %v, stderr: %q", pid, err, exitErr.Stderr)
		}
		t.Fatalf("check process %d with ps: %v", pid, err)
	}
	return !strings.HasPrefix(strings.TrimSpace(string(out)), "Z")
}

// pidExists reports whether pid belongs to any process, zombies included.
func pidExists(t *testing.T, pid int) bool {
	t.Helper()
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil, errors.Is(err, syscall.EPERM):
		return true
	case errors.Is(err, syscall.ESRCH):
		return false
	}
	t.Fatalf("check process %d: %v", pid, err)
	return false
}

// SIGTERM sent to ahoy alone, as kill or a CI timeout sends it, is passed on
// to the command, and ahoy waits for the command's trap to finish.
func TestSigtermIsPassedToTheCommand(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  serve:
    cmd: |
      trap 'kill $!; sleep 0.2; echo "cleaned up" > cleaned; exit 3' TERM
      touch ready
      sleep 30 & wait
`)

	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ahoyBin, "serve")
	killProcessGroupOnCancel(cmd)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	waitForFile(t, filepath.Join(dir, "ready"))
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err := cmd.Wait()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("want ahoy to fail with the trap's exit code, got %v", err)
	}
	status := exitErr.Sys().(syscall.WaitStatus)
	if status.Signaled() {
		t.Fatalf("ahoy was killed by %v instead of waiting for the command", status.Signal())
	}
	if _, err := os.Stat(filepath.Join(dir, "cleaned")); err != nil {
		t.Errorf("trap didn't finish before ahoy exited: %v", err)
	}
}

// A SIGINT that ahoy's parent ignores, as bash does for a background job in a
// script, stays ignored for the command, as it does when the command runs
// directly.
func TestIgnoredSigintIsInherited(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  show:
    cmd: trap -p INT
`)

	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", `trap '' INT; exec "$0" show`, ahoyBin)
	killProcessGroupOnCancel(cmd)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("ahoy failed: %v, output %q", err, out)
	}
	if !strings.Contains(string(out), "trap -- '' SIGINT") {
		t.Errorf("command didn't inherit the ignored SIGINT, trap -p INT printed %q", out)
	}
}

// waitForFile waits until path exists.
func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(commandTimeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

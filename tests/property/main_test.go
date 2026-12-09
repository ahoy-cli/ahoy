// Package property runs property-based tests against a built ahoy binary.
//
// It is a separate Go module so that Hegel, and the native libhegel binaries
// it embeds, stay out of ahoy's go.mod and its committed vendor directory.
package property

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"hegel.dev/go/hegel"
)

// ahoyBin is the path to the ahoy binary built once in TestMain.
var ahoyBin string

// commandTimeout bounds every ahoy run, so a hang fails the test rather than
// stalling it.
const commandTimeout = 10 * time.Second

// casesEnv raises the number of test cases for a deeper run, for example
// AHOY_PROPERTY_CASES=2000 go test ./...
const casesEnv = "AHOY_PROPERTY_CASES"

// options returns the Hegel options every property uses.
func options(t testing.TB) []hegel.Option {
	value := os.Getenv(casesEnv)
	if value == "" {
		return nil
	}
	cases, err := strconv.Atoi(value)
	if err != nil || cases < 1 {
		t.Fatalf("%s must be a positive integer, got %q", casesEnv, value)
	}
	return []hegel.Option{hegel.WithTestCases(cases)}
}

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "ahoy-property-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create temp dir:", err)
		return 1
	}
	defer os.RemoveAll(dir)

	ahoyBin = filepath.Join(dir, "ahoy")
	build := exec.Command("go", "build", "-C", "../..", "-o", ahoyBin, ".")
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "build ahoy:", err)
		return 1
	}
	return m.Run()
}

// result holds what one ahoy run produced.
type result struct {
	stdout   []byte
	stderr   []byte
	exitCode int
}

// runAhoy runs the ahoy binary in dir with args and an environment that does
// not leak AHOY_* settings from the caller. A run that outlasts
// commandTimeout is an error, so a hang can't pass as a result.
func runAhoy(dir string, args ...string) (result, error) {
	return runAhoyWithin(commandTimeout, dir, args...)
}

// runAhoyWithin is runAhoy with its own timeout.
func runAhoyWithin(timeout time.Duration, dir string, args ...string) (result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, ahoyBin, args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + dir,
		"LC_ALL=C",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// Ahoy starts commands of its own, which can keep the output pipes open
	// after ahoy is killed. Kill them all and stop waiting on the pipes soon
	// after.
	killProcessGroupOnCancel(cmd)
	cmd.WaitDelay = time.Second
	err := cmd.Run()

	res := result{stdout: stdout.Bytes(), stderr: stderr.Bytes()}
	if ctx.Err() != nil {
		return res, fmt.Errorf("ahoy %q timed out after %s, stderr: %q", args, timeout, res.stderr)
	}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		res.exitCode = 0
	case errors.As(err, &exitErr):
		res.exitCode = exitErr.ExitCode()
	default:
		return res, fmt.Errorf("run ahoy: %w", err)
	}
	return res, nil
}

// writeFile writes content to name inside dir, failing the test on error.
func writeFile(t testing.TB, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// crashed reports whether ahoy's output shows a Go runtime panic.
func crashed(res result) bool {
	return bytes.Contains(res.stderr, []byte("panic:")) ||
		bytes.Contains(res.stderr, []byte("goroutine "))
}

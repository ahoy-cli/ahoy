package main

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// signalHelperEnv tells the test binary, run again as a child process, to
// act as one of the processes in TestInterruptWaitsForTheCommand.
const signalHelperEnv = "AHOY_SIGNAL_HELPER"

// signalHelperDirEnv is the directory the helper processes write to.
const signalHelperDirEnv = "AHOY_SIGNAL_HELPER_DIR"

// ctrlBreakEvent is CTRL_BREAK_EVENT from the Windows console API.
const ctrlBreakEvent = 1

// TestSignalHelper isn't a test: it is the code the test binary runs when
// started as a helper process.
func TestSignalHelper(t *testing.T) {
	dir := os.Getenv(signalHelperDirEnv)
	switch os.Getenv(signalHelperEnv) {
	case "ahoy":
		// Stands in for Ahoy: runs the command the way Ahoy does.
		command := exec.Command(os.Args[0], "-test.run=^TestSignalHelper$")
		command.Env = append(os.Environ(), signalHelperEnv+"=command")
		if err := runCommand(command); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "command":
		// Stands in for a command with a trap: it cleans up when
		// interrupted, taking a moment to do so.
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt)
		if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o600); err != nil {
			os.Exit(2)
		}
		// Give up after a while, so a test that fails before sending the
		// interrupt doesn't leave this process running.
		select {
		case <-interrupts:
		case <-time.After(30 * time.Second):
			os.Exit(3)
		}
		time.Sleep(200 * time.Millisecond)
		if err := os.WriteFile(filepath.Join(dir, "cleaned"), nil, 0o600); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
}

// An interrupt from the console reaches the command, and Ahoy waits for the
// command to clean up rather than exiting under it (issue #95). Windows can
// only send Ctrl+C to every process on the console, which here would include
// go test itself, so this sends Ctrl+Break to Ahoy's process group instead.
// Go reports both as os.Interrupt, so they take the same path.
func TestInterruptWaitsForTheCommand(t *testing.T) {
	dir := t.TempDir()
	ahoy := exec.Command(os.Args[0], "-test.run=^TestSignalHelper$")
	ahoy.Env = append(os.Environ(), signalHelperEnv+"=ahoy", signalHelperDirEnv+"="+dir)
	ahoy.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	if err := ahoy.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ahoy.Process.Kill() })

	waitForHelperFile(t, filepath.Join(dir, "ready"))
	generate := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	if ok, _, err := generate.Call(ctrlBreakEvent, uintptr(ahoy.Process.Pid)); ok == 0 {
		t.Fatalf("send Ctrl+Break: %v", err)
	}

	err := ahoy.Wait()
	if err != nil {
		t.Errorf("ahoy exited with %v, want it to wait for the command and exit 0", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cleaned")); err != nil {
		t.Errorf("command didn't finish cleaning up before ahoy exited: %v", err)
	}
}

// waitForHelperFile waits until path exists.
func waitForHelperFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

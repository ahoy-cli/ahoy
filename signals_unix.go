//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// runCommand runs command and waits for it to finish, even when Ahoy is
// interrupted (issue #95). Ctrl+C and Ctrl+\ reach the command directly,
// because it shares the terminal's foreground process group, so Ahoy lets
// the command handle them. SIGTERM is usually sent to Ahoy alone, such as by
// kill or a CI timeout, so it is passed on.
func runCommand(command *exec.Cmd) error {
	caught := []os.Signal{syscall.SIGQUIT, syscall.SIGTERM}
	// A SIGINT ignored by Ahoy's parent, as bash does for a background job in
	// a script, stays ignored so the command inherits it. Catching it would
	// give the command the default action instead.
	if !signal.Ignored(syscall.SIGINT) {
		caught = append(caught, syscall.SIGINT)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, caught...)
	defer signal.Stop(signals)

	if err := command.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	for {
		select {
		case sig := <-signals:
			if sig == syscall.SIGTERM {
				_ = command.Process.Signal(sig)
			}
		case err := <-done:
			if sig, ok := killedBy(err); ok {
				exitBySignal(sig)
			}
			return err
		}
	}
}

// killedBy reports the signal that killed the command, if it was SIGINT or
// SIGTERM. Other signals, such as SIGQUIT, make the Go runtime print a stack
// dump rather than die quietly, so Ahoy doesn't copy them.
func killedBy(err error) (syscall.Signal, bool) {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return 0, false
	}
	status, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		return 0, false
	}
	sig := status.Signal()
	if sig != syscall.SIGINT && sig != syscall.SIGTERM {
		return 0, false
	}
	return sig, true
}

// exitBySignal ends Ahoy with sig, so the shell sees it was killed the same
// way as the command. A shell relies on this to stop a loop that calls ahoy
// when Ctrl+C is pressed.
func exitBySignal(sig syscall.Signal) {
	signal.Reset(sig)
	_ = syscall.Kill(os.Getpid(), sig)
	// The signal is normally delivered before Kill returns. If it isn't,
	// exit with the code a shell gives a command killed by sig.
	time.Sleep(time.Second)
	os.Exit(128 + int(sig))
}

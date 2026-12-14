//go:build windows

package main

import (
	"os"
	"os/exec"
	"os/signal"
)

// runCommand runs command and waits for it to finish, even when Ahoy is
// interrupted (issue #95). Windows sends Ctrl+C and Ctrl+Break to every
// process attached to the console, so the command already gets them and Ahoy
// only needs to stay running until the command exits.
func runCommand(command *exec.Cmd) error {
	// Signals are caught to keep Ahoy alive and deliberately left unread.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	defer signal.Stop(signals)

	return command.Run()
}

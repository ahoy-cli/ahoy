//go:build windows

package property

import "os/exec"

// killProcessGroupOnCancel leaves cmd's default cancel, which kills only
// ahoy. Windows has no process groups to signal this way, and cmd.WaitDelay
// still stops a run waiting on pipes its commands hold open.
func killProcessGroupOnCancel(cmd *exec.Cmd) {}

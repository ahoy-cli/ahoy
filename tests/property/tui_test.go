//go:build !windows

package property

// TUI tests run ahoy in a pseudo-terminal, the way a person runs it, to check
// that full-screen and interactive programs (BubbleTea apps, editors, pagers)
// get the real terminal: a TTY on every stream, raw keystrokes, the window
// size and resize signals, and their output unchanged.

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"hegel.dev/go/hegel"
)

// ptyTimeout bounds each wait for output from a program in the terminal.
const ptyTimeout = 10 * time.Second

// terminal is a program running in a pseudo-terminal, with everything it
// writes collected.
type terminal struct {
	ptmx *os.File
	cmd  *exec.Cmd
	done chan struct{}

	mu  sync.Mutex
	out bytes.Buffer

	closeOnce sync.Once
}

// startTerminal runs name with args in dir inside a rows by cols terminal.
func startTerminal(t testing.TB, dir string, rows, cols uint16, name string, args ...string) *terminal {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C", "TERM=xterm-256color"}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: rows, Cols: cols})
	if err != nil {
		t.Fatalf("start %s in a terminal: %v", name, err)
	}
	term := &terminal{ptmx: ptmx, cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(term.done)
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			term.mu.Lock()
			term.out.Write(buf[:n])
			term.mu.Unlock()
			if err != nil {
				// Linux reports EIO once the program has exited and the
				// terminal has closed, macOS reports EOF. Both mean done.
				return
			}
		}
	}()
	t.Cleanup(term.close)
	return term
}

// output returns everything the program has written so far.
func (term *terminal) output() []byte {
	term.mu.Lock()
	defer term.mu.Unlock()
	return bytes.Clone(term.out.Bytes())
}

// waitFor waits until the program has written want.
func (term *terminal) waitFor(t testing.TB, want string) {
	t.Helper()
	deadline := time.Now().Add(ptyTimeout)
	for time.Now().Before(deadline) {
		if bytes.Contains(term.output(), []byte(want)) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q, got %q", want, term.output())
}

// wait waits for the program to exit and all its output to be read, closes
// the terminal, and returns that output. Closing here rather than only in
// t.Cleanup matters inside a property, where the cleanup runs once at the end
// of the whole test and thousands of cases would run out of terminals.
func (term *terminal) wait(t testing.TB) []byte {
	t.Helper()
	defer term.close()
	exited := make(chan error, 1)
	go func() { exited <- term.cmd.Wait() }()
	select {
	case err := <-exited:
		var exitErr *exec.ExitError
		if err != nil && !errors.As(err, &exitErr) {
			t.Fatalf("wait: %v", err)
		}
	case <-time.After(ptyTimeout):
		t.Fatalf("timed out waiting for exit, got %q", term.output())
	}
	select {
	case <-term.done:
	case <-time.After(ptyTimeout):
		t.Fatalf("timed out reading output, got %q", term.output())
	}
	return term.output()
}

// close stops the program if it's still running and closes the terminal. It
// is safe to call more than once.
func (term *terminal) close() {
	term.closeOnce.Do(func() {
		if term.cmd.ProcessState == nil && term.cmd.Process != nil {
			_ = term.cmd.Process.Kill()
		}
		_ = term.ptmx.Close()
	})
}

// A command run by ahoy in a terminal has a TTY on stdin, stdout and stderr,
// and sees the terminal's size.
func TestCommandGetsTheTerminal(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  tty:
    cmd: |
      [ -t 0 ] && echo "stdin tty"
      [ -t 1 ] && echo "stdout tty"
      [ -t 2 ] && echo "stderr tty"
      echo "size $(stty size)"
`)

	out := string(startTerminal(t, dir, 40, 120, ahoyBin, "tty").wait(t))
	for _, want := range []string{"stdin tty", "stdout tty", "stderr tty", "size 40 120"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q is missing %q", out, want)
		}
	}
}

// Keystrokes reach a command in raw mode byte for byte, as a TUI reads them.
func TestRawKeystrokesReachTheCommand(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  keys:
    cmd: |
      stty raw -echo
      echo ready
      keys=$(dd bs=1 count=4 2>/dev/null | od -An -tx1 | tr -d ' \n')
      stty sane
      echo "keys=$keys"
`)

	term := startTerminal(t, dir, 24, 80, ahoyBin, "keys")
	term.waitFor(t, "ready")
	// Up arrow, then Ctrl+A, which a terminal in cooked mode would not pass.
	if _, err := term.ptmx.Write([]byte("\x1b[A\x01")); err != nil {
		t.Fatal(err)
	}
	if out := string(term.wait(t)); !strings.Contains(out, "keys=1b5b4101") {
		t.Errorf("command didn't receive the keys, output %q", out)
	}
}

// A command sees the terminal being resized, which is how a TUI knows to
// redraw.
func TestResizeReachesTheCommand(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  resize:
    cmd: |
      trap 'echo "resized $(stty size)"; exit 0' WINCH
      echo ready
      while :; do sleep 0.05; done
`)

	term := startTerminal(t, dir, 24, 80, ahoyBin, "resize")
	term.waitFor(t, "ready")
	if err := pty.Setsize(term.ptmx, &pty.Winsize{Rows: 50, Cols: 100}); err != nil {
		t.Fatal(err)
	}
	term.waitFor(t, "resized 50 100")
	term.wait(t)
}

// Whatever bytes a command writes, escape sequences included, reach the
// terminal through ahoy exactly as they do when the command runs on its own.
func TestTerminalOutputMatchesRunningDirectly(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  show:
    cmd: cat payload.bin
`)
	// Escape sequences a TUI typically writes, mixed into the random bytes.
	sequences := []string{
		"\x1b[?1049h", "\x1b[?1049l", "\x1b[2J", "\x1b[H", "\x1b[31m", "\x1b[0m",
		"\x1b[?25l", "\x1b[?25h", "\x1b]0;title\x07", "\x1b]52;c;aGk=\x07", "\r", "\n",
	}
	chunk := hegel.OneOf(
		hegel.Map(hegel.SampledFrom(sequences), func(s string) []byte { return []byte(s) }),
		hegel.Binary(0, 50),
	)

	hegel.Test(t, func(ht *hegel.T) {
		payload := bytes.Join(hegel.Draw(ht, hegel.Lists(chunk).MaxSize(10)), nil)
		writeFile(ht, dir, "payload.bin", string(payload))

		direct := startTerminal(ht, dir, 24, 80, "bash", "-c", "cat payload.bin").wait(ht)
		viaAhoy := startTerminal(ht, dir, 24, 80, ahoyBin, "show").wait(ht)
		if !bytes.Equal(viaAhoy, direct) {
			ht.Fatalf("through ahoy %q, directly %q", viaAhoy, direct)
		}
	}, options(t)...)
}

// Ctrl+C reaches a command through ahoy, and ahoy waits for the command's
// trap to finish rather than exiting under it (issue #95).
func TestCtrlCWaitsForTheCommandsTrap(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  serve:
    cmd: |
      trap 'kill $!; sleep 0.2; echo "cleaned up"; exit 3' INT
      echo ready
      sleep 30 & wait
`)

	term := startTerminal(t, dir, 24, 80, ahoyBin, "serve")
	term.waitFor(t, "ready")
	if _, err := term.ptmx.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
	out := string(term.wait(t))
	status := term.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if status.Signaled() {
		t.Fatalf("ahoy was killed by %v before the trap finished, output %q", status.Signal(), out)
	}
	if status.ExitStatus() == 0 {
		t.Errorf("ahoy exited 0, want the trap's failure, output %q", out)
	}
	if !strings.Contains(out, "cleaned up") {
		t.Errorf("trap didn't finish, output %q", out)
	}
}

// When Ctrl+C kills a command, ahoy is killed by SIGINT too, as the command
// is when run directly, so a shell loop that calls ahoy stops.
func TestCtrlCKillsAhoyLikeTheCommand(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  serve:
    cmd: |
      echo ready
      sleep 30
`)

	term := startTerminal(t, dir, 24, 80, ahoyBin, "serve")
	term.waitFor(t, "ready")
	if _, err := term.ptmx.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
	out := string(term.wait(t))
	status := term.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !status.Signaled() || status.Signal() != syscall.SIGINT {
		t.Errorf("ahoy exited with %v, want killed by SIGINT, output %q", term.cmd.ProcessState, out)
	}
}

// Ctrl+\ reaches a command's trap through ahoy, as Ctrl+C does, and ahoy
// doesn't print the Go stack dump it would by default.
func TestCtrlBackslashWaitsForTheCommandsTrap(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  serve:
    cmd: |
      trap 'kill $!; sleep 0.2; echo "cleaned up"; exit 0' QUIT
      echo ready
      sleep 30 & wait
`)

	term := startTerminal(t, dir, 24, 80, ahoyBin, "serve")
	term.waitFor(t, "ready")
	if _, err := term.ptmx.Write([]byte{0x1c}); err != nil {
		t.Fatal(err)
	}
	out := string(term.wait(t))
	if code := term.cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("ahoy exited %d, want 0 from the trap, output %q", code, out)
	}
	if !strings.Contains(out, "cleaned up") {
		t.Errorf("trap didn't finish, output %q", out)
	}
	if strings.Contains(out, "goroutine") {
		t.Errorf("ahoy printed a stack dump, output %q", out)
	}
}

// A command that runs ahoy again, as configs often do to reuse a command,
// still gets to clean up on Ctrl+C. Every ahoy in the chain waits for the one
// it started.
func TestCtrlCWaitsThroughNestedAhoy(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  up:
    cmd: '"`+ahoyBin+`" serve'
  serve:
    cmd: |
      trap 'kill $!; sleep 0.2; echo "cleaned up"; exit 3' INT
      echo ready
      sleep 30 & wait
`)

	term := startTerminal(t, dir, 24, 80, ahoyBin, "up")
	term.waitFor(t, "ready")
	if _, err := term.ptmx.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
	out := string(term.wait(t))
	status := term.cmd.ProcessState.Sys().(syscall.WaitStatus)
	if status.Signaled() {
		t.Fatalf("ahoy was killed by %v before the trap finished, output %q", status.Signal(), out)
	}
	if !strings.Contains(out, "cleaned up") {
		t.Errorf("trap didn't finish, output %q", out)
	}
}

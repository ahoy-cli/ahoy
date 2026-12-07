package property

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// printArgsConfig defines a command that prints each argument it receives,
// NUL-terminated, so any argument can be recovered exactly.
const printArgsConfig = `ahoyapi: v2
commands:
  args:
    usage: Print each argument
    cmd: |
      for a in "$@"; do printf '%s\0' "$a"; done
`

// trickyArgs are arguments that ahoy, cobra or a shell could plausibly claim
// or reinterpret instead of passing through.
var trickyArgs = []string{
	"--", "-", "-f", "--file", "-v", "--verbose", "-h", "--help",
	"--version", "-version", "help", "--generate-bash-completion",
	"*", "$HOME", "`id`", "$(id)", "'", `"`, `\`, "a b", " ", "",
	"{{cmd}}", "{{name}}", "-f=x.yml", "--verbose=false",
}

// withoutNUL filters out strings containing NUL, which the OS can't pass as
// a process argument.
func withoutNUL(g hegel.Generator[string]) hegel.Generator[string] {
	return hegel.Filter(g, func(s string) bool {
		return !strings.ContainsRune(s, 0)
	})
}

// argument draws either a tricky argument or arbitrary text.
func argument() hegel.Generator[string] {
	return hegel.OneOf(hegel.SampledFrom(trickyArgs), withoutNUL(hegel.Text().MaxSize(20)))
}

// splitNUL splits NUL-terminated output into its fields.
func splitNUL(out []byte) []string {
	fields := []string{}
	for _, field := range bytes.SplitAfter(out, []byte{0}) {
		if len(field) == 0 {
			continue
		}
		fields = append(fields, string(field[:len(field)-1]))
	}
	return fields
}

// Every argument after the command name reaches the command unchanged,
// except a single leading "--", which ahoy drops. A trailing
// --generate-bash-completion is the hook urfave/cli completion scripts use,
// so ahoy answers it instead (see flag.go).
func TestArgumentsPassThroughUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", printArgsConfig)

	hegel.Test(t, func(ht *hegel.T) {
		args := hegel.Draw(ht, hegel.Lists(argument()).MaxSize(8))
		ht.Assume(len(args) == 0 || args[len(args)-1] != "--generate-bash-completion")

		res, err := runAhoy(dir, append([]string{"args"}, args...)...)
		if err != nil {
			ht.Fatal(err)
		}
		if res.timedOut {
			ht.Fatalf("ahoy timed out")
		}
		if res.exitCode != 0 {
			ht.Fatalf("exit code %d, stderr: %q", res.exitCode, res.stderr)
		}

		want := args
		if len(want) > 0 && want[0] == "--" {
			want = want[1:]
		}
		got := splitNUL(res.stdout)
		if !slices.Equal(got, want) {
			ht.Fatalf("command received %q, want %q", got, want)
		}
	}, options(t)...)
}

// Ahoy exits 0 when the command succeeds and 1 when it fails, whatever exit
// code the command returned.
func TestExitCodeIsZeroOrOne(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  exit:
    cmd: exit "$1"
`)

	hegel.Test(t, func(ht *hegel.T) {
		code := hegel.Draw(ht, hegel.Integers(0, 255))

		res, err := runAhoy(dir, "exit", strconv.Itoa(code))
		if err != nil {
			ht.Fatal(err)
		}
		want := 0
		if code != 0 {
			want = 1
		}
		if res.exitCode != want {
			ht.Fatalf("command exited %d, ahoy exited %d, want %d", code, res.exitCode, want)
		}
	}, options(t)...)
}

// Whatever bytes a successful command writes to stdout and stderr reach the
// caller unchanged.
func TestOutputPassesThroughUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
commands:
  output:
    cmd: cat out.bin; cat err.bin >&2
`)

	hegel.Test(t, func(ht *hegel.T) {
		stdout := hegel.Draw(ht, hegel.Binary(0, 200))
		stderr := hegel.Draw(ht, hegel.Binary(0, 200))
		writeFile(ht, dir, "out.bin", string(stdout))
		writeFile(ht, dir, "err.bin", string(stderr))

		res, err := runAhoy(dir, "output")
		if err != nil {
			ht.Fatal(err)
		}
		if res.exitCode != 0 {
			ht.Fatalf("exit code %d", res.exitCode)
		}
		if !bytes.Equal(res.stdout, stdout) {
			ht.Fatalf("stdout %q, want %q", res.stdout, stdout)
		}
		if !bytes.Equal(res.stderr, stderr) {
			ht.Fatalf("stderr %q, want %q", res.stderr, stderr)
		}
	}, options(t)...)
}

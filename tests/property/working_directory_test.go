package property

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hegel.dev/go/hegel"
)

// dirNames are awkward directory names that are valid on every platform.
var dirNames = []string{"a", "b c", "..d", "-e", "$HOME", "'q'", "é", "~"}

// relativeDir draws a path of up to four directories, or "." for none.
func relativeDir() hegel.Generator[string] {
	return hegel.Map(hegel.Lists(hegel.SampledFrom(dirNames)).MaxSize(4), func(parts []string) string {
		if len(parts) == 0 {
			return "."
		}
		return strings.Join(parts, "/")
	})
}

// From any directory in a project, a command runs in its own 'dir', and
// AHOY_CWD leads from the project root back to where ahoy was called.
func TestCommandAndInvocationDirectories(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		root, err := filepath.EvalSymlinks(ht.TempDir())
		if err != nil {
			ht.Fatal(err)
		}
		calledFrom := hegel.Draw(ht, relativeDir())
		dir := hegel.Draw(ht, relativeDir())
		for _, path := range []string{calledFrom, dir} {
			if err := os.MkdirAll(filepath.Join(root, path), 0o755); err != nil {
				ht.Fatal(err)
			}
		}
		// The './' stops a directory really named '~' meaning the home one.
		writeFile(ht, root, ".ahoy.yml", `ahoyapi: v2
commands:
  show:
    dir: "./`+dir+`"
    cmd: printf '%s\0' "$(pwd -P)" "$AHOY_CWD"
`)

		res, err := runAhoy(filepath.Join(root, calledFrom), "show")
		if err != nil {
			ht.Fatal(err)
		}
		if res.exitCode != 0 {
			ht.Fatalf("exit code %d, stderr: %q", res.exitCode, res.stderr)
		}
		got := splitNUL(res.stdout)
		if len(got) != 2 {
			ht.Fatalf("got %q, want two values", got)
		}
		if want := filepath.Join(root, dir); got[0] != want {
			ht.Fatalf("command ran in %q, want %q", got[0], want)
		}
		if got[1] != calledFrom {
			ht.Fatalf("AHOY_CWD = %q, want %q", got[1], calledFrom)
		}
	}, options(t)...)
}

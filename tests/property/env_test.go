package property

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"hegel.dev/go/hegel"
)

// envKeys is a small key set, so the same key often appears more than once
// and in both env files.
var envKeys = []string{"P_A", "P_B", "P_C", "P_D"}

type envEntry struct {
	key   string
	value string
}

// envEntries draws KEY=VALUE lines. Values can be any text without a newline
// (the line separator) or NUL (which the OS can't pass in an environment).
func envEntries() hegel.Generator[[]envEntry] {
	value := hegel.Filter(hegel.Text().MaxSize(20), func(s string) bool {
		return !strings.ContainsAny(s, "\n\x00")
	})
	entry := hegel.Composite(func(tc hegel.TestCase) envEntry {
		return envEntry{
			key:   hegel.Draw(tc, hegel.SampledFrom(envKeys)),
			value: hegel.Draw(tc, value),
		}
	})
	return hegel.Lists(entry).MaxSize(6)
}

func envFileContent(entries []envEntry) string {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString(e.key + "=" + e.value + "\n")
	}
	return b.String()
}

// A variable set in the command's env file overrides the global env file,
// and a later line overrides an earlier one in the same file. Ahoy trims
// whitespace around each line, so a value loses its trailing whitespace.
func TestEnvFilePrecedence(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, ".ahoy.yml", `ahoyapi: v2
env: global.env
commands:
  env:
    env: command.env
    cmd: |
      for k in "$@"; do printf '%s\0' "${!k-<unset>}"; done
`)

	hegel.Test(t, func(ht *hegel.T) {
		global := hegel.Draw(ht, envEntries())
		command := hegel.Draw(ht, envEntries())
		writeFile(ht, dir, "global.env", envFileContent(global))
		writeFile(ht, dir, "command.env", envFileContent(command))

		want := map[string]string{}
		for _, e := range slices.Concat(global, command) {
			want[e.key] = strings.TrimRightFunc(e.value, unicode.IsSpace)
		}

		res, err := runAhoy(dir, append([]string{"env"}, envKeys...)...)
		if err != nil {
			ht.Fatal(err)
		}
		if res.exitCode != 0 {
			ht.Fatalf("exit code %d, stderr: %q", res.exitCode, res.stderr)
		}
		got := splitNUL(res.stdout)
		for i, key := range envKeys {
			expected, ok := want[key]
			if !ok {
				expected = "<unset>"
			}
			if got[i] != expected {
				ht.Fatalf("%s = %q, want %q", key, got[i], expected)
			}
		}
	}, options(t)...)
}

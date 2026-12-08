package property

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"unicode"

	"hegel.dev/go/hegel"
)

// marker is created by any configured command or entrypoint that runs.
const marker = "ran.marker"

// inspectionArgs only look at a config, so none of them may run a command.
func inspectionArgs(name string) [][]string {
	return [][]string{
		{},
		{"--help"},
		{"-h"},
		{"--version"},
		{"config", "validate"},
		{"help", name},
		{"--generate-bash-completion"},
		{"__complete", ""},
		{"__complete", name, ""},
		{"completion", "bash"},
	}
}

// markingConfig draws a config whose every command and entrypoint would
// create the marker file if run.
func markingConfig() hegel.Generator[string] {
	touch := "touch " + marker
	return hegel.Composite(func(tc hegel.TestCase) string {
		commands := map[string]any{}
		for _, name := range hegel.Draw(tc, hegel.Lists(withoutNUL(commandName())).MaxSize(4)) {
			cmd := map[string]any{"cmd": touch}
			if hegel.Draw(tc, hegel.Booleans()) {
				cmd["imports"] = hegel.Draw(tc, hegel.Lists(hegel.SampledFrom(configFiles)).MaxSize(2))
			}
			if hegel.Draw(tc, hegel.Booleans()) {
				cmd["aliases"] = hegel.Draw(tc, hegel.Lists(withoutNUL(commandName())).MaxSize(2))
			}
			commands[name] = cmd
		}
		cfg := map[string]any{"ahoyapi": "v2", "commands": commands}
		if hegel.Draw(tc, hegel.Booleans()) {
			cfg["entrypoint"] = []string{"sh", "-c", touch + "; {{cmd}}"}
		}
		out, err := json.Marshal(cfg)
		if err != nil {
			panic(err)
		}
		return string(out)
	})
}

// Listing, help, validation and completion never run a configured command,
// so it's safe to inspect an untrusted .ahoy.yml.
func TestInspectingNeverRunsCommands(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		writeFile(ht, dir, ".ahoy.yml", hegel.Draw(ht, markingConfig()))
		writeFile(ht, dir, "a.yml", hegel.Draw(ht, markingConfig()))
		name := hegel.Draw(ht, withoutNUL(commandName()))

		for _, args := range inspectionArgs(name) {
			res, err := runAhoy(dir, args...)
			if err != nil {
				ht.Fatal(err)
			}
			checkHandled(ht, args, res)
			if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
				ht.Fatalf("ahoy %q ran a command", args)
			}
		}
	}, options(t)...)
}

// controlChar returns the first terminal control character in out, other
// than newline and tab, and whether there was one.
func controlChar(out []byte) (rune, bool) {
	for _, r := range string(out) {
		if r == '\n' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return r, true
		}
	}
	return 0, false
}

// Text from an untrusted config, such as a command name, usage or import
// path, can't put terminal control sequences (ESC, carriage return and so on)
// into what ahoy prints when listing or validating.
func TestInspectionOutputHasNoControlCharacters(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		text := hegel.Text().MaxSize(10)
		name := hegel.Draw(ht, text)
		// Process arguments can't hold NUL, so the help argument is drawn
		// separately and name stays unrestricted to test the config key.
		helpArg := hegel.Draw(ht, withoutNUL(text))
		cfg := map[string]any{
			"ahoyapi": "v2",
			"usage":   hegel.Draw(ht, text),
			"env":     hegel.Draw(ht, text),
			"commands": map[string]any{
				name: map[string]any{
					"usage":       hegel.Draw(ht, text),
					"description": hegel.Draw(ht, text),
					"imports":     []string{hegel.Draw(ht, text)},
					"aliases":     []string{hegel.Draw(ht, text)},
				},
			},
		}
		out, err := json.Marshal(cfg)
		if err != nil {
			ht.Fatal(err)
		}
		writeFile(ht, dir, ".ahoy.yml", string(out))

		for _, args := range [][]string{{}, {"config", "validate"}, {"help", helpArg}} {
			if len(args) == 2 && args[0] == "help" && !hegel.Draw(ht, hegel.Booleans()) {
				continue
			}
			res, err := runAhoy(dir, args...)
			if err != nil {
				ht.Fatal(err)
			}
			checkHandled(ht, args, res)
			if r, ok := controlChar(res.stdout); ok {
				ht.Fatalf("ahoy %q printed control character %U to stdout:\n%q", args, r, res.stdout)
			}
			if r, ok := controlChar(res.stderr); ok {
				ht.Fatalf("ahoy %q printed control character %U to stderr:\n%q", args, r, res.stderr)
			}
		}
	}, options(t)...)
}

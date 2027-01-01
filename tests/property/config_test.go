package property

import (
	"bytes"
	"encoding/json"
	"testing"

	"hegel.dev/go/hegel"
)

// configFiles are the files a generated config can import, including itself
// and files that never exist.
var configFiles = []string{".ahoy.yml", "a.yml", "b.yml", "missing.yml", "~/nowhere.yml", "../outside.yml", ""}

// safeCmds keeps generated commands harmless: the property is about how ahoy
// handles the config, not what the commands do.
var safeCmds = []string{"true", "false", "exit 3", "echo hi", `printf '%s' "$@"`, ""}

// safeEntrypoints mixes valid and broken entrypoints that run nothing harmful.
var safeEntrypoints = [][]string{
	nil,
	{},
	{"bash", "-c", "{{cmd}}", "{{name}}"},
	{"sh", "-c", "{{cmd}}"},
	{"{{cmd}}"},
	{"ahoy-property-no-such-binary"},
}

func commandName() hegel.Generator[string] {
	return hegel.OneOf(
		hegel.SampledFrom([]string{"a", "b", "help", "init", "config", "completion", "-v", "--", "", " "}),
		hegel.Text().MaxSize(10),
	)
}

func command() hegel.Generator[map[string]any] {
	return hegel.Composite(func(tc hegel.TestCase) map[string]any {
		cmd := map[string]any{}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["cmd"] = hegel.Draw(tc, hegel.SampledFrom(safeCmds))
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["usage"] = hegel.Draw(tc, hegel.Text().MaxSize(30))
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["imports"] = hegel.Draw(tc, hegel.Lists(hegel.SampledFrom(configFiles)).MaxSize(3))
			cmd["optional"] = hegel.Draw(tc, hegel.Booleans())
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["aliases"] = hegel.Draw(tc, hegel.Lists(commandName()).MaxSize(3))
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["hide"] = true
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["env"] = hegel.Draw(tc, hegel.SampledFrom(configFiles))
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cmd["dir"] = hegel.Draw(tc, hegel.OneOf(
				hegel.SampledFrom([]string{".", "..", "~", "/", "a.yml", "missing", ""}),
				hegel.Text().MaxSize(10),
			))
		}
		return cmd
	})
}

// config draws an ahoy config as JSON, which is also valid YAML.
func config() hegel.Generator[string] {
	return hegel.Composite(func(tc hegel.TestCase) string {
		cfg := map[string]any{
			"ahoyapi":  hegel.Draw(tc, hegel.SampledFrom([]string{"v2", "v2", "v2", "v1", ""})),
			"commands": hegel.Draw(tc, hegel.Maps(commandName(), command()).MaxSize(4)),
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cfg["entrypoint"] = hegel.Draw(tc, hegel.SampledFrom(safeEntrypoints))
		}
		if hegel.Draw(tc, hegel.Booleans()) {
			cfg["env"] = hegel.Draw(tc, hegel.SampledFrom(configFiles))
		}
		out, err := json.Marshal(cfg)
		if err != nil {
			panic(err)
		}
		return string(out)
	})
}

// checkHandled fails the test case if ahoy crashed or returned an exit code
// other than 0 or 1. runAhoy already fails a run that hangs.
func checkHandled(ht *hegel.T, args []string, res result) {
	if crashed(res) {
		ht.Fatalf("ahoy %q crashed:\n%s", args, res.stderr)
	}
	if res.exitCode != 0 && res.exitCode != 1 {
		ht.Fatalf("ahoy %q exited %d, stderr: %q", args, res.exitCode, res.stderr)
	}
}

// Whatever the config and imports contain, ahoy lists, validates and runs
// commands without crashing or hanging.
func TestGeneratedConfigsAreHandled(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		writeFile(ht, dir, ".ahoy.yml", hegel.Draw(ht, config()))
		writeFile(ht, dir, "a.yml", hegel.Draw(ht, config()))
		writeFile(ht, dir, "b.yml", hegel.Draw(ht, config()))
		name := hegel.Draw(ht, withoutNUL(commandName()))
		sub := hegel.Draw(ht, withoutNUL(commandName()))

		for _, args := range [][]string{
			{},
			{"--help"},
			{"config", "validate"},
			{name},
			{name, sub},
			{name, "--help"},
		} {
			res, err := runAhoy(dir, args...)
			if err != nil {
				ht.Fatal(err)
			}
			checkHandled(ht, args, res)
		}
	}, options(t)...)
}

// A config that stops ahoy from starting never passes validation. It is one
// that 'ahoy --help' can't list, because ahoy exits while building commands.
func TestValidationFailsWhenAhoyCannotStart(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		writeFile(ht, dir, ".ahoy.yml", hegel.Draw(ht, config()))
		writeFile(ht, dir, "a.yml", hegel.Draw(ht, config()))
		writeFile(ht, dir, "b.yml", hegel.Draw(ht, config()))

		start, err := runAhoy(dir, "--help")
		if err != nil {
			ht.Fatal(err)
		}
		validate, err := runAhoy(dir, "config", "validate")
		if err != nil {
			ht.Fatal(err)
		}
		if !bytes.Contains(validate.stdout, []byte("Ahoy Configuration Validator")) {
			ht.Fatalf("validate printed no report, stderr: %q", validate.stderr)
		}
		stopped := start.exitCode != 0
		if stopped && validate.exitCode == 0 {
			ht.Fatalf("validate passed a config that stops ahoy: %q\nreport:\n%s", start.stderr, validate.stdout)
		}
		claimsStopped := bytes.Contains(validate.stdout, []byte("so Ahoy can't start"))
		if claimsStopped && !stopped {
			ht.Fatalf("validate says ahoy can't start, but it did\nreport:\n%s", validate.stdout)
		}
	}, options(t)...)
}

// 'ahoy config validate' reports a duplicate command exactly when a file
// defines the same name twice, whether the file is the main config or an import.
func TestValidationReportsDuplicateCommands(t *testing.T) {
	names := []string{"build", "test", "123", "0123", "yes", "true", `"null"`, `"~"`, "1.0", "1.00"}
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		drawn := hegel.Draw(ht, hegel.Lists(hegel.SampledFrom(names)).MinSize(1).MaxSize(5))
		commands := "ahoyapi: v2\ncommands:\n"
		seen := map[string]bool{}
		duplicated := false
		for _, name := range drawn {
			duplicated = duplicated || seen[name]
			seen[name] = true
			// Unquoted, null and ~ aren't names, so those are always quoted.
			if name[0] != '"' && hegel.Draw(ht, hegel.Booleans()) {
				name = `"` + name + `"`
			}
			commands += "  " + name + ":\n    cmd: echo hi\n"
		}

		if hegel.Draw(ht, hegel.Booleans()) {
			writeFile(ht, dir, "a.yml", commands)
			commands = "ahoyapi: v2\ncommands:\n  tools:\n    imports: [a.yml]\n"
		}
		writeFile(ht, dir, ".ahoy.yml", commands)

		res, err := runAhoy(dir, "config", "validate")
		if err != nil {
			ht.Fatal(err)
		}
		reported := bytes.Contains(res.stdout, []byte("is defined more than once"))
		if reported != duplicated || (res.exitCode != 0) != duplicated {
			ht.Fatalf("names %q: duplicated = %v, reported = %v, exit code %d\nreport:\n%s", drawn, duplicated, reported, res.exitCode, res.stdout)
		}
	}, options(t)...)
}

// Arbitrary text in .ahoy.yml never crashes ahoy.
func TestArbitraryConfigTextIsHandled(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		dir := ht.TempDir()
		content := hegel.Draw(ht, hegel.OneOf(
			hegel.Text().MaxSize(200),
			hegel.Map(hegel.Text().MaxSize(200), func(s string) string { return "ahoyapi: v2\n" + s }),
		))
		writeFile(ht, dir, ".ahoy.yml", content)

		for _, args := range [][]string{{}, {"config", "validate"}} {
			res, err := runAhoy(dir, args...)
			if err != nil {
				ht.Fatal(err)
			}
			checkHandled(ht, args, res)
		}
	}, options(t)...)
}

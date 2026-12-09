package main

import (
	"bytes"
	"maps"
	"slices"
	"testing"

	"github.com/spf13/cobra"
)

func TestSanitiseDisplayText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain text is unchanged", "Build the project", "Build the project"},
		{"unicode text is unchanged", "Déploy 🚀 ✅ 日本", "Déploy 🚀 ✅ 日本"},
		{"newlines and tabs are kept", "line one\n\tline two", "line one\n\tline two"},
		{"ESC is escaped", "\x1b[2Jcleared", `\x1b[2Jcleared`},
		{"OSC 52 clipboard write is escaped", "\x1b]52;c;aGk=\x07", `\x1b]52;c;aGk=\x07`},
		{"carriage return is escaped", "safe\rforged", `safe\x0dforged`},
		{"DEL is escaped", "a\x7fb", `a\x7fb`},
		{"C1 control is escaped", "a\u009bb", `a\x9bb`},
		{"bidi override is escaped", "user\u202etxt.exe", `user\u202etxt.exe`},
		{"bidi isolate is escaped", "a\u2066b\u2069", `a\u2066b\u2069`},
		{"invalid UTF-8 is escaped", "a\x9bb\xff", `a\x9bb\xff`},
		{"replacement character is unchanged", "a\uFFFDb", "a\uFFFDb"},
		{"empty string", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sanitiseDisplayText(tt.input); got != tt.want {
				t.Errorf("sanitiseDisplayText(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsSafeCommandName(t *testing.T) {
	safe := []string{"build", "db:import", "café", "-v", " ", ""}
	unsafe := []string{"\x1b[31mred", "a\nb", "a\tb", "a\u202eb", "a\xffb", "a\x00b"}
	for _, name := range safe {
		if !isSafeCommandName(name) {
			t.Errorf("isSafeCommandName(%q) = false, want true", name)
		}
	}
	for _, name := range unsafe {
		if isSafeCommandName(name) {
			t.Errorf("isSafeCommandName(%q) = true, want false", name)
		}
	}
}

func TestDisplayWriterSanitises(t *testing.T) {
	var buf bytes.Buffer
	w := displayWriter{out: &buf}
	input := []byte("path: \x1b[2J\n")
	n, err := w.Write(input)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(input) {
		t.Errorf("Write returned %d, want %d", n, len(input))
	}
	if got, want := buf.String(), "path: \\x1b[2J\n"; got != want {
		t.Errorf("wrote %q, want %q", got, want)
	}
}

func TestDropReservedCommands(t *testing.T) {
	s := newAppState()
	commands := map[string]Command{
		"config":                  {Cmd: "true"},
		"config extra":            {Cmd: "true"},
		"help":                    {Imports: []string{"missing.ahoy.yml"}},
		"completion":              {Cmd: "true"},
		cobra.ShellCompRequestCmd: {Cmd: "true"},
		"init":                    {Cmd: "true"},
		"build":                   {Cmd: "true", Aliases: []string{"help", "b", "config"}},
		"build config":            {Cmd: "true"},
	}

	kept := s.dropReservedCommands(commands)

	names := slices.Sorted(maps.Keys(kept))
	if want := []string{"build", "build config", "init"}; !slices.Equal(names, want) {
		t.Fatalf("kept %q, want %q", names, want)
	}
	if want := []string{"b"}; !slices.Equal(kept["build"].Aliases, want) {
		t.Errorf("build aliases = %q, want %q", kept["build"].Aliases, want)
	}
}

func TestValidateCommandNames(t *testing.T) {
	tests := []struct {
		name      string
		cmdName   string
		aliases   []string
		wantTypes []string
	}{
		{"ordinary name", "build", []string{"b"}, nil},
		{"init can be replaced", "init", nil, nil},
		{"reserved name", "config", nil, []string{issueTypeReservedName}},
		{"reserved first word", "config extra", nil, []string{issueTypeReservedName}},
		{"reserved name later in the key", "build config", nil, nil},
		{"reserved alias", "build", []string{"help"}, []string{issueTypeReservedName}},
		{"unsafe name", "\x1b[31mred", nil, []string{issueTypeUnsafeName}},
		{"unsafe alias", "build", []string{"b\x1b"}, []string{issueTypeUnsafeName}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			issues := validateCommandNames(tt.cmdName, Command{Aliases: tt.aliases}, ".ahoy.yml")
			var types []string
			for _, issue := range issues {
				types = append(types, issue.Type)
				if issue.Severity != severityWarning {
					t.Errorf("severity = %q, want %q", issue.Severity, severityWarning)
				}
				if !isSafeCommandName(issue.Message) || !isSafeCommandName(issue.Field) {
					t.Errorf("issue text has control characters: %q / %q", issue.Message, issue.Field)
				}
			}
			if !slices.Equal(types, tt.wantTypes) {
				t.Errorf("issue types = %q, want %q", types, tt.wantTypes)
			}
		})
	}
}

func TestSanitiseName(t *testing.T) {
	if got, want := sanitiseName("a\n\tb\x1b"), `a\n\tb\x1b`; got != want {
		t.Errorf("sanitiseName = %q, want %q", got, want)
	}
}

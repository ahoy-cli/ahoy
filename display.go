package main

// display.go - keeps text from a config file from controlling the terminal.
//
// Anyone can put an .ahoy.yml in a repository, and people run `ahoy` or
// `ahoy config validate` in a fresh clone to see what it offers. Those must be
// safe: they must not run the config's code, and the config's text must not
// be able to drive the terminal through escape sequences.
//
// Only Ahoy's own output is cleaned. A command's stdin, stdout and stderr are
// the terminal itself, untouched, so TUIs and coloured output work as before.

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

// reservedCommandNames are the top-level names Ahoy's own commands answer
// to. A config can't take them, as a command name or an alias, so
// `ahoy help`, `ahoy config validate` and shell completion always run Ahoy's
// code and never the config's. "init" isn't reserved: replacing it with your
// own command has worked since v2.
var reservedCommandNames = map[string]bool{
	"help":                          true,
	"config":                        true,
	"completion":                    true,
	cobra.ShellCompRequestCmd:       true,
	cobra.ShellCompNoDescRequestCmd: true,
}

// isTerminalControl reports whether a terminal acts on r rather than showing
// it: control characters such as ESC, which start escape sequences that can
// rewrite the screen or set the clipboard, and bidirectional formatting
// characters, which make text display differently from what it is.
func isTerminalControl(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

// sanitiseDisplayText escapes terminal control characters and invalid UTF-8
// in config-derived text, writing them as \x1b or \u202e so the content stays
// visible. Invalid UTF-8 is escaped because some terminals read a stray byte
// such as 0x9b as a C1 control. Newlines and tabs are kept so multi-line
// descriptions and Ahoy's own messages still format.
func sanitiseDisplayText(value string) string {
	var b strings.Builder
	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, value[i])
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case isTerminalControl(r) && r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case isTerminalControl(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(value[i : i+size])
		}
		i += size
	}
	return b.String()
}

// nameBreaks escapes the whitespace that sanitiseDisplayText keeps but that
// has no place in a name quoted on one line.
var nameBreaks = strings.NewReplacer("\n", `\n`, "\t", `\t`)

// sanitiseName escapes a config-derived name for quoting in a one-line
// message: control characters, invalid UTF-8, newlines and tabs.
func sanitiseName(name string) string {
	return nameBreaks.Replace(sanitiseDisplayText(name))
}

// isSafeCommandName reports whether name can be shown and typed as it is:
// valid UTF-8 with no terminal control characters, newlines or tabs.
func isSafeCommandName(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	return strings.IndexFunc(name, isTerminalControl) < 0
}

// displayWriter cleans everything written through it with
// sanitiseDisplayText. Each Write must hold whole characters, which is true
// of fmt's print functions.
type displayWriter struct {
	out io.Writer
}

func (w displayWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(w.out, sanitiseDisplayText(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// dropReservedCommands removes top-level commands and aliases that use a
// reserved name, warning about each, so Ahoy's own command always answers. It
// runs on the config before any command is built, so a reserved command's
// imports are never loaded and can't stop Ahoy with an error. A key is
// matched by the text before its first space, which is the name Cobra uses.
func (s *appState) dropReservedCommands(commands map[string]Command) map[string]Command {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)

	kept := make(map[string]Command, len(commands))
	for _, name := range names {
		cmd := commands[name]
		if effectiveName, _, _ := strings.Cut(name, " "); reservedCommandNames[effectiveName] {
			s.logger(logLevelWarn, "Command '"+sanitiseName(name)+"' is ignored because Ahoy has a built-in command with that name. Rename it in your .ahoy.yml.")
			continue
		}
		aliases := []string{}
		for _, alias := range cmd.Aliases {
			if reservedCommandNames[alias] {
				s.logger(logLevelWarn, "Alias '"+alias+"' of command '"+sanitiseName(name)+"' is ignored because Ahoy has a built-in command with that name.")
				continue
			}
			aliases = append(aliases, alias)
		}
		cmd.Aliases = aliases
		kept[name] = cmd
	}
	return kept
}

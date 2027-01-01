package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"gopkg.in/yaml.v2"
)

// mergeKeyPattern matches a YAML merge key, such as '<<: *defaults', but not a
// longer name that ends in '<<'.
var mergeKeyPattern = regexp.MustCompile(`(?m)((?:^|[{,])[ \t]*)<<(\s*:)`)

// renamedMergeKey stands in for '<<' to turn a merge key into an ordinary one.
// It is a private-use character, so it won't clash with a real name.
const renamedMergeKey = "\uE000"

// definedName is a command name as written in a config. Every definition gets
// its own pointer, so a map with these keys keeps the duplicates that yaml.v2
// drops from a map with string keys.
type definedName struct {
	name *string
}

// UnmarshalYAML reads the name as a string, as Config does, so that names such
// as 123 and yes keep their text.
func (d *definedName) UnmarshalYAML(unmarshal func(any) error) error {
	d.name = new(string)
	return unmarshal(d.name)
}

// ignoredValue accepts any YAML value and discards it.
type ignoredValue struct{}

// UnmarshalYAML does nothing, because only the command names matter.
func (*ignoredValue) UnmarshalYAML(func(any) error) error {
	return nil
}

// definitionCounts is how many times a config defines each command.
type definitionCounts map[string]int

// UnmarshalYAML counts the names in a 'commands' block. It adds to the counts
// so far, because Ahoy combines the blocks of a config that has several.
func (counts *definitionCounts) UnmarshalYAML(unmarshal func(any) error) error {
	var definitions map[definedName]ignoredValue
	if err := unmarshal(&definitions); err != nil {
		return err
	}
	if *counts == nil {
		*counts = definitionCounts{}
	}
	for definition := range definitions {
		if definition.name != nil && *definition.name != renamedMergeKey {
			(*counts)[*definition.name]++
		}
	}
	return nil
}

// duplicateCommandNames returns, in order, the command names that a config
// file defines more than once. It reads the file again, because the decoded
// Config only has the last definition of each.
//
// A command that overrides one from a merge key is valid YAML, so merged
// commands aren't counted.
func duplicateCommandNames(configFile string) ([]string, error) {
	data, err := os.ReadFile(configFile)
	if err != nil {
		return nil, err
	}

	var config struct {
		Commands definitionCounts
	}
	data = mergeKeyPattern.ReplaceAll(data, []byte("${1}"+renamedMergeKey+"${2}"))
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	var names []string
	for name, count := range config.Commands {
		if count > 1 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// addDuplicateCommands records the command names defined more than once within
// a file. The same name in different files isn't a duplicate: the last import
// wins, as documented.
func (set *configSet) addDuplicateCommands() {
	for _, source := range set.sources {
		isMain := source.importPath == ""
		path := set.mainFile
		if !isMain {
			path = expandPath(source.importPath, filepath.Dir(set.mainFile))
		}

		names, err := duplicateCommandNames(path)
		if err != nil {
			set.issues = append(set.issues, ValidationIssue{
				Type:     issueTypeDuplicateCommand,
				Severity: severityWarning,
				Message:  fmt.Sprintf("Can't check for duplicate command names: %s", err),
				File:     set.fileOf(source),
				Field:    "commands",
			})
			continue
		}

		for _, name := range names {
			// Ahoy ignores these commands, which is reported separately.
			if !isSafeCommandName(name) || (isMain && isReservedCommandName(name)) {
				continue
			}
			set.issues = append(set.issues, ValidationIssue{
				Type:       issueTypeDuplicateCommand,
				Severity:   severityError,
				Message:    fmt.Sprintf("Command '%s' is defined more than once; only the last definition is used and the others are lost.", name),
				File:       set.fileOf(source),
				Field:      "commands." + name,
				Suggestion: "Remove the duplicate definition or give each command a distinct name.",
			})
		}
	}
}

package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// configSource is a config that 'ahoy config validate' checks: the main one or
// one that it imports.
type configSource struct {
	config Config
	// importPath is the path as the importing config gives it. It is empty for
	// the main config.
	importPath string
}

// configSet is the main config, first, and every config it imports, directly
// or through another import.
type configSet struct {
	mainFile string
	sources  []configSource
	// issues are the imported files that exist but can't be loaded.
	issues []ValidationIssue
}

// loadConfigSet reads the files a config imports. Like running a command, it
// resolves every path from the main config's directory and leaves out the
// imports of commands Ahoy ignores.
func loadConfigSet(config Config, mainFile string) configSet {
	set := configSet{mainFile: mainFile}
	set.add(configSource{config: config}, map[string]bool{normalizePath(mainFile): true})
	return set
}

// add appends a config and, in name order, the files its commands import. Each
// file is read once, however many commands import it, which also stops a
// circular import from looping.
func (set *configSet) add(source configSource, visited map[string]bool) {
	set.sources = append(set.sources, source)
	isMain := source.importPath == ""

	for _, name := range sortedCommandNames(source.config) {
		if !isSafeCommandName(name) || (isMain && isReservedCommandName(name)) {
			continue
		}
		for _, importPath := range source.config.Commands[name].Imports {
			fullPath := expandPath(importPath, filepath.Dir(set.mainFile))
			// An empty path is skipped at run time, and validateImport
			// reports a file that doesn't exist.
			if importPath == "" || visited[normalizePath(fullPath)] || !fileExists(fullPath) {
				continue
			}
			visited[normalizePath(fullPath)] = true

			config, err := getConfig(fullPath)
			if err != nil {
				set.issues = append(set.issues, ValidationIssue{
					Type:       issueTypeInvalidImport,
					Severity:   severityError,
					Message:    fmt.Sprintf("Import file '%s' for command '%s' can't be loaded, so its commands are missing: %s", importPath, name, err),
					File:       set.fileOf(source),
					Field:      fmt.Sprintf("commands.%s.imports", name),
					Suggestion: "Fix the imported file.",
				})
				continue
			}
			set.add(configSource{config: config, importPath: importPath}, visited)
		}
	}
}

// fileOf returns the file to report for a config's issues.
func (set *configSet) fileOf(source configSource) string {
	if source.importPath == "" {
		return set.mainFile
	}
	return source.importPath
}

// sortedCommandNames returns a config's command names in order, so reports
// come out the same each time.
func sortedCommandNames(config Config) []string {
	names := make([]string, 0, len(config.Commands))
	for name := range config.Commands {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// isReservedCommandName reports whether a top-level command name clashes with
// one of Ahoy's own. Cobra names a command by the text before the first space.
func isReservedCommandName(name string) bool {
	effectiveName, _, _ := strings.Cut(name, " ")
	return reservedCommandNames[effectiveName]
}

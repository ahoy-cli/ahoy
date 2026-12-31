package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	// visited are the files read so far. Comparing files rather than paths
	// also works when a path goes through a symbolic link.
	visited []os.FileInfo
	// issues are the imported files that exist but can't be loaded.
	issues []ValidationIssue
}

// loadConfigSet reads the files a config imports. Like running a command, it
// resolves every path from the main config's directory and leaves out the
// imports of commands Ahoy ignores.
func loadConfigSet(config Config, mainFile string) configSet {
	set := configSet{mainFile: mainFile}
	// A main file that can't be read here can't be imported again either.
	if info, err := os.Stat(mainFile); err == nil {
		set.visited = append(set.visited, info)
	}
	set.add(configSource{config: config})
	return set
}

// add appends a config and, in name order, the files its commands import. Each
// file is read once, however many commands import it, which also stops a
// circular import from looping.
func (set *configSet) add(source configSource) {
	set.sources = append(set.sources, source)
	isMain := source.importPath == ""

	for _, name := range sortedCommandNames(source.config) {
		if !isSafeCommandName(name) || (isMain && isReservedCommandName(name)) {
			continue
		}
		for _, importPath := range source.config.Commands[name].Imports {
			// validateImport reports a missing file.
			if importIsMissing(importPath, set.mainFile) {
				continue
			}
			fullPath := expandPath(importPath, filepath.Dir(set.mainFile))
			info, err := os.Stat(fullPath)
			if err != nil {
				set.addInvalidImport(source, name, importPath, err, "Check the import path and its permissions.")
				continue
			}
			if set.hasVisited(info) {
				continue
			}
			set.visited = append(set.visited, info)

			config, err := getConfig(fullPath)
			if err != nil {
				set.addInvalidImport(source, name, importPath, err, "Check the imported file.")
				continue
			}
			set.add(configSource{config: config, importPath: importPath})
		}
	}
}

// hasVisited reports whether a file has already been read.
func (set *configSet) hasVisited(info os.FileInfo) bool {
	return slices.ContainsFunc(set.visited, func(visited os.FileInfo) bool {
		return os.SameFile(visited, info)
	})
}

// addInvalidImport records an imported file that exists but can't be loaded.
func (set *configSet) addInvalidImport(source configSource, cmdName, importPath string, err error, suggestion string) {
	set.issues = append(set.issues, ValidationIssue{
		Type:       issueTypeInvalidImport,
		Severity:   severityError,
		Message:    fmt.Sprintf("Import file '%s' for command '%s' can't be loaded, so its commands are missing: %s", importPath, cmdName, err),
		File:       set.fileOf(source),
		Field:      fmt.Sprintf("commands.%s.imports", cmdName),
		Suggestion: suggestion,
	})
}

// importIsMissing reports whether an imported file doesn't exist. A file that
// can't be accessed isn't missing: like running a command, validation treats
// that as an error. An empty path counts as missing, because Ahoy skips it.
func importIsMissing(importPath, mainFile string) bool {
	if importPath == "" {
		return true
	}
	_, err := os.Stat(expandPath(importPath, filepath.Dir(mainFile)))
	return os.IsNotExist(err)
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

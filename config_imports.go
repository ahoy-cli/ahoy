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
	// issues are the imported files that exist but can't be loaded, and the
	// problems that stop Ahoy from starting.
	issues []ValidationIssue
}

// importWalk follows imports the way getCommands does.
type importWalk struct {
	set *configSet
	// loading are the files being imported at this point in the walk, to
	// skip circular imports.
	loading map[string]bool
	// configs are the imported files read so far, by path. A file that can't
	// be loaded is nil.
	configs map[string]*Config
	// reported are the problems already added, because a file can be
	// imported more than once.
	reported map[string]bool
	// unsafeNamesIgnored counts commands left out because of their names.
	unsafeNamesIgnored int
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
	set.addStartupIssues()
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

// addStartupIssues records every command that would stop Ahoy from starting.
func (set *configSet) addStartupIssues() {
	walk := importWalk{
		set:      set,
		loading:  map[string]bool{normalizePath(set.mainFile): true},
		configs:  map[string]*Config{},
		reported: map[string]bool{},
	}
	walk.countCommands(set.sources[0])
}

// countCommands returns how many commands a config adds, and records the
// broken ones. A broken command is counted, so that the command importing it
// isn't reported as well.
func (walk *importWalk) countCommands(source configSource) int {
	isMain := source.importPath == ""
	count := 0
	for _, name := range sortedCommandNames(source.config) {
		if !isSafeCommandName(name) {
			walk.unsafeNamesIgnored++
			continue
		}
		if isMain && isReservedCommandName(name) {
			continue
		}
		cmd := source.config.Commands[name]
		if problem := commandProblem(cmd); problem != "" {
			walk.report(source, ValidationIssue{
				Type:       issueTypeInvalidCommand,
				Message:    fmt.Sprintf("Command '%s' %s, so Ahoy can't start.", name, problem),
				Field:      "commands." + name,
				Suggestion: "Set either 'cmd' or a list of 'imports'.",
			})
			count++
			continue
		}
		ignoredBefore := walk.unsafeNamesIgnored
		if cmd.Imports == nil || walk.countImportedCommands(cmd.Imports) > 0 {
			count++
			continue
		}
		// Ahoy leaves out an optional command, and one whose imported
		// commands were all ignored for their names.
		onlyUnsafeNames := walk.unsafeNamesIgnored > ignoredBefore &&
			len(missingImports(cmd.Imports, filepath.Dir(walk.set.mainFile))) == 0
		if cmd.Optional || onlyUnsafeNames {
			continue
		}
		walk.report(source, ValidationIssue{
			Type:       issueTypeNoCommands,
			Message:    fmt.Sprintf("Command '%s' doesn't import any commands, so Ahoy can't start.", name),
			Field:      fmt.Sprintf("commands.%s.imports", name),
			Suggestion: "Import at least one file that has commands, or add 'optional: true'.",
		})
		count++
	}
	return count
}

// countImportedCommands returns how many commands a list of imports adds.
func (walk *importWalk) countImportedCommands(imports []string) int {
	count := 0
	for _, importPath := range imports {
		if importPath == "" {
			continue
		}
		fullPath := expandPath(importPath, filepath.Dir(walk.set.mainFile))
		normalisedPath := normalizePath(fullPath)
		if walk.loading[normalisedPath] {
			continue
		}
		config := walk.load(fullPath)
		if config == nil {
			continue
		}
		walk.loading[normalisedPath] = true
		count += walk.countCommands(configSource{config: *config, importPath: importPath})
		delete(walk.loading, normalisedPath)
	}
	return count
}

// load reads an imported file once. It returns nil if the file can't be
// loaded, which is reported when the set is loaded.
func (walk *importWalk) load(fullPath string) *Config {
	if config, ok := walk.configs[fullPath]; ok {
		return config
	}
	walk.configs[fullPath] = nil
	if config, err := getConfig(fullPath); err == nil {
		walk.configs[fullPath] = &config
	}
	return walk.configs[fullPath]
}

// report records a problem in a config once.
func (walk *importWalk) report(source configSource, issue ValidationIssue) {
	issue.Severity = severityError
	issue.File = walk.set.fileOf(source)
	key := issue.File + "\n" + issue.Field
	if walk.reported[key] {
		return
	}
	walk.reported[key] = true
	walk.set.issues = append(walk.set.issues, issue)
}

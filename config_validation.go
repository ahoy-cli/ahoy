package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v2"
)

// ValidationIssue represents a configuration validation problem.
type ValidationIssue struct {
	Type            string // One of the issueType* constants.
	Severity        string // One of the severity* constants.
	Message         string
	File            string
	Field           string
	Feature         string
	RequiredVersion string
	CurrentVersion  string
	Suggestion      string
}

// ValidationResult contains all validation issues found.
type ValidationResult struct {
	Issues   []ValidationIssue
	HasError bool
}

// FeatureSupport defines which minimum Ahoy version is required for each feature.
var FeatureSupport = map[string]string{
	featureCommandAliases:   "v2.1.0",
	featureOptionalImports:  "v2.2.0",
	featureMultipleEnvFiles: "v2.5.0",
	featureSchemaValidation: "v2.6.0",
	featureOptionalEnvFiles: "v3.0.1",
	featureCommandDir:       "v3.2.0",
}

// GetAhoyVersion returns the current Ahoy version, or a simulated version for testing.
func GetAhoyVersion() string {
	if simulateVersion != "" {
		return simulateVersion
	}
	if version == "" {
		return "development"
	}
	return version
}

// VersionSupports checks if a given version supports a specific feature.
func VersionSupports(currentVersion, feature string) bool {
	requiredVersion, exists := FeatureSupport[feature]
	if !exists {
		return true
	}
	// Development builds are assumed to support all features.
	if currentVersion == "development" || currentVersion == "" {
		return true
	}
	return compareVersions(currentVersion, requiredVersion) >= 0
}

// compareVersions compares two semantic version strings.
// Returns -1 if v1 < v2, 0 if v1 == v2, 1 if v1 > v2.
func compareVersions(v1, v2 string) int {
	v1 = strings.TrimPrefix(v1, "v")
	v2 = strings.TrimPrefix(v2, "v")

	v1Parts := strings.SplitN(v1, "-", 2)
	v2Parts := strings.SplitN(v2, "-", 2)

	v1Core := v1Parts[0]
	v2Core := v2Parts[0]

	var v1PreRelease, v2PreRelease string
	if len(v1Parts) > 1 {
		v1PreRelease = v1Parts[1]
	}
	if len(v2Parts) > 1 {
		v2PreRelease = v2Parts[1]
	}

	coreParts1 := strings.Split(v1Core, ".")
	coreParts2 := strings.Split(v2Core, ".")

	for i := range 3 {
		var p1, p2 int
		if i < len(coreParts1) {
			p1, _ = strconv.Atoi(coreParts1[i])
		}
		if i < len(coreParts2) {
			p2, _ = strconv.Atoi(coreParts2[i])
		}
		if p1 < p2 {
			return -1
		} else if p1 > p2 {
			return 1
		}
	}

	v1HasPre := len(v1Parts) > 1
	v2HasPre := len(v2Parts) > 1

	if !v1HasPre && !v2HasPre {
		return 0
	}
	if !v1HasPre && v2HasPre {
		return 1 // Normal version > pre-release.
	}
	if v1HasPre && !v2HasPre {
		return -1 // Pre-release < normal version.
	}
	// Compare pre-release labels segment by segment so multi-digit numeric
	// identifiers sort correctly (e.g. rc10 > rc9).
	pre1Segs := strings.Split(v1PreRelease, ".")
	pre2Segs := strings.Split(v2PreRelease, ".")
	maxLen := len(pre1Segs)
	if len(pre2Segs) > maxLen {
		maxLen = len(pre2Segs)
	}
	for i := range maxLen {
		var s1, s2 string
		if i < len(pre1Segs) {
			s1 = pre1Segs[i]
		}
		if i < len(pre2Segs) {
			s2 = pre2Segs[i]
		}
		n1, err1 := strconv.Atoi(s1)
		n2, err2 := strconv.Atoi(s2)
		if err1 == nil && err2 == nil {
			if n1 < n2 {
				return -1
			} else if n1 > n2 {
				return 1
			}
		} else {
			// When strconv.Atoi fails on empty strings, the
			// string comparison naturally handles the edge case
			// correctly by treating empty segments as sorting
			// lower than non-empty ones, which
			// aligns with SemVer 2.0 specification.
			if s1 < s2 {
				return -1
			} else if s1 > s2 {
				return 1
			}
		}
	}
	return 0
}

// ValidateConfig performs comprehensive validation of an Ahoy configuration
// and the files it imports.
func ValidateConfig(config Config, configFile string) ValidationResult {
	return validateConfigSet(loadConfigSet(config, configFile))
}

// validateConfigSet validates a config that has been loaded with its imports.
func validateConfigSet(set configSet) ValidationResult {
	config, configFile := set.sources[0].config, set.mainFile
	result := ValidationResult{
		Issues: []ValidationIssue{},
	}

	currentVersion := GetAhoyVersion()

	if config.AhoyAPI != "v2" {
		result.Issues = append(result.Issues, ValidationIssue{
			Type:     issueTypeVersionMismatch,
			Severity: severityError,
			Message:  fmt.Sprintf("Unsupported API version '%s'. Only 'v2' is currently supported.", config.AhoyAPI),
			File:     configFile,
			Field:    "ahoyapi",
		})
		result.HasError = true
	}

	for _, source := range set.sources {
		result.Issues = append(result.Issues, validateSource(source, set, currentVersion)...)
	}
	result.Issues = append(result.Issues, set.issues...)

	for _, issue := range result.Issues {
		if issue.Severity == severityError {
			result.HasError = true
			break
		}
	}

	return result
}

// validateSource validates the settings and commands of one config in a set.
func validateSource(source configSource, set configSet, currentVersion string) []ValidationIssue {
	// Paths in an imported file start from the main config's directory, so
	// every check gets the main file. The issues are then given the file they
	// are really in.
	issues := validateFeatures(source.config, set.mainFile, currentVersion)
	for _, cmdName := range sortedCommandNames(source.config) {
		cmd := source.config.Commands[cmdName]
		issues = append(issues, validateCommandNames(cmdName, cmd, set.mainFile)...)
		issues = append(issues, validateCommand(cmdName, cmd, set.mainFile, currentVersion)...)
	}
	if source.importPath == "" {
		return issues
	}

	// Reserved names only apply to top-level commands.
	issues = slices.DeleteFunc(issues, func(issue ValidationIssue) bool {
		return issue.Type == issueTypeReservedName
	})
	for i := range issues {
		issues[i].File = source.importPath
	}
	return issues
}

// validateFeatures checks for features that may not be supported in the current version.
func validateFeatures(config Config, configFile, currentVersion string) []ValidationIssue {
	var issues []ValidationIssue

	if configMarksAnEnvFileOptional(config) && !VersionSupports(currentVersion, featureOptionalEnvFiles) {
		issues = append(issues, ValidationIssue{
			Type:            issueTypeVersionMismatch,
			Severity:        severityWarning,
			Message:         "An env file is marked 'optional'. Older versions of Ahoy read that entry as a file path and will fail to parse the config.",
			File:            configFile,
			Field:           "env",
			Feature:         featureOptionalEnvFiles,
			RequiredVersion: FeatureSupport[featureOptionalEnvFiles],
			CurrentVersion:  currentVersion,
			Suggestion:      "Upgrade Ahoy, or list the file as a plain path if it must work with older versions.",
		})
	}

	if len(config.Env) > 1 && !VersionSupports(currentVersion, featureMultipleEnvFiles) {
		issues = append(issues, ValidationIssue{
			Type:            issueTypeVersionMismatch,
			Severity:        severityWarning,
			Message:         "Multiple environment files detected. This feature requires proper support.",
			File:            configFile,
			Field:           "env",
			Feature:         featureMultipleEnvFiles,
			RequiredVersion: FeatureSupport[featureMultipleEnvFiles],
			CurrentVersion:  currentVersion,
			Suggestion:      "Multiple env files are partially supported. Upgrade for full compatibility.",
		})
	}

	return issues
}

// validateCommandNames reports a command name or alias that Ahoy ignores:
// one that clashes with a built-in command, or one with control characters
// (see display.go). It runs on the top-level config, where reserved names
// apply.
func validateCommandNames(cmdName string, cmd Command, configFile string) []ValidationIssue {
	var issues []ValidationIssue
	shown := sanitiseName(cmdName)

	if !isSafeCommandName(cmdName) {
		return append(issues, ValidationIssue{
			Type:       issueTypeUnsafeName,
			Severity:   severityWarning,
			Message:    fmt.Sprintf("Command '%s' has control characters in its name, so Ahoy ignores it.", shown),
			File:       configFile,
			Field:      "commands." + shown,
			Suggestion: "Rename the command using printable characters only.",
		})
	}
	// Cobra names a command by the text before the first space, so the key
	// "config extra" is the command "config".
	effectiveName, _, _ := strings.Cut(cmdName, " ")
	if reservedCommandNames[effectiveName] {
		issues = append(issues, ValidationIssue{
			Type:       issueTypeReservedName,
			Severity:   severityWarning,
			Message:    fmt.Sprintf("Command '%s' clashes with Ahoy's built-in '%s' command, so Ahoy ignores it.", shown, sanitiseName(effectiveName)),
			File:       configFile,
			Field:      "commands." + shown,
			Suggestion: "Rename the command.",
		})
	}

	for _, alias := range cmd.Aliases {
		shownAlias := sanitiseName(alias)
		switch {
		case !isSafeCommandName(alias):
			issues = append(issues, ValidationIssue{
				Type:       issueTypeUnsafeName,
				Severity:   severityWarning,
				Message:    fmt.Sprintf("Alias '%s' of command '%s' has control characters, so Ahoy ignores it.", shownAlias, shown),
				File:       configFile,
				Field:      "commands." + shown + ".aliases",
				Suggestion: "Use printable characters only.",
			})
		case reservedCommandNames[alias]:
			issues = append(issues, ValidationIssue{
				Type:       issueTypeReservedName,
				Severity:   severityWarning,
				Message:    fmt.Sprintf("Alias '%s' of command '%s' clashes with Ahoy's built-in '%s' command, so Ahoy ignores it.", shownAlias, shown, shownAlias),
				File:       configFile,
				Field:      "commands." + shown + ".aliases",
				Suggestion: "Remove or rename the alias.",
			})
		}
	}
	return issues
}

// validateCommand validates a single command configuration.
func validateCommand(cmdName string, cmd Command, configFile, currentVersion string) []ValidationIssue {
	var issues []ValidationIssue

	if cmd.Optional && !VersionSupports(currentVersion, featureOptionalImports) {
		issues = append(issues, ValidationIssue{
			Type:            issueTypeVersionMismatch,
			Severity:        severityError,
			Message:         fmt.Sprintf("Command '%s' uses 'optional: true' which requires Ahoy %s or later", cmdName, FeatureSupport[featureOptionalImports]),
			File:            configFile,
			Field:           fmt.Sprintf("commands.%s.optional", cmdName),
			Feature:         featureOptionalImports,
			RequiredVersion: FeatureSupport[featureOptionalImports],
			CurrentVersion:  currentVersion,
			Suggestion:      "Upgrade Ahoy or remove 'optional: true' from the command",
		})
	}

	if len(cmd.Aliases) > 0 && !VersionSupports(currentVersion, featureCommandAliases) {
		issues = append(issues, ValidationIssue{
			Type:            issueTypeVersionMismatch,
			Severity:        severityWarning,
			Message:         fmt.Sprintf("Command '%s' uses aliases which require Ahoy %s or later", cmdName, FeatureSupport[featureCommandAliases]),
			File:            configFile,
			Field:           fmt.Sprintf("commands.%s.aliases", cmdName),
			Feature:         featureCommandAliases,
			RequiredVersion: FeatureSupport[featureCommandAliases],
			CurrentVersion:  currentVersion,
			Suggestion:      "Upgrade Ahoy for full alias support",
		})
	}

	for _, importPath := range cmd.Imports {
		issues = append(issues, validateImport(cmdName, importPath, cmd.Optional, configFile, currentVersion)...)
	}

	for _, envFile := range cmd.Env {
		issues = append(issues, validateEnvFile(cmdName, envFile, configFile)...)
	}

	issues = append(issues, validateCommandDir(cmdName, cmd, configFile, currentVersion)...)

	return issues
}

// validateCommandDir checks a command's 'dir': that this version supports it,
// that it is on a command that runs something, and that it exists.
func validateCommandDir(cmdName string, cmd Command, configFile, currentVersion string) []ValidationIssue {
	if cmd.Dir == "" {
		return nil
	}

	var issues []ValidationIssue
	field := fmt.Sprintf("commands.%s.dir", cmdName)

	if !VersionSupports(currentVersion, featureCommandDir) {
		issues = append(issues, ValidationIssue{
			Type:            issueTypeVersionMismatch,
			Severity:        severityWarning,
			Message:         fmt.Sprintf("Command '%s' uses 'dir', which requires Ahoy %s or later. Older versions ignore it and run the command in the config file's directory.", cmdName, FeatureSupport[featureCommandDir]),
			File:            configFile,
			Field:           field,
			Feature:         featureCommandDir,
			RequiredVersion: FeatureSupport[featureCommandDir],
			CurrentVersion:  currentVersion,
			Suggestion:      "Upgrade Ahoy, or use 'cd' in the command if it must work with older versions.",
		})
	}

	if cmd.Cmd == "" {
		return append(issues, ValidationIssue{
			Type:       issueTypeIgnoredField,
			Severity:   severityWarning,
			Message:    fmt.Sprintf("Command '%s' sets 'dir' but has no 'cmd', so 'dir' is ignored. It doesn't apply to imported commands.", cmdName),
			File:       configFile,
			Field:      field,
			Suggestion: "Set 'dir' on each imported command instead.",
		})
	}

	info, err := os.Stat(expandPath(cmd.Dir, filepath.Dir(configFile)))
	switch {
	case err != nil:
		issues = append(issues, ValidationIssue{
			Type:       issueTypeMissingFile,
			Severity:   severityWarning,
			Message:    fmt.Sprintf("Directory '%s' for command '%s' can't be used, so the command will fail: %s", cmd.Dir, cmdName, err),
			File:       configFile,
			Field:      field,
			Suggestion: fmt.Sprintf("Create the directory '%s' or correct 'dir'. Relative paths start from the main config file's directory.", cmd.Dir),
		})
	case !info.IsDir():
		issues = append(issues, ValidationIssue{
			Type:       issueTypeMissingFile,
			Severity:   severityWarning,
			Message:    fmt.Sprintf("'%s' for command '%s' is not a directory, so the command will fail.", cmd.Dir, cmdName),
			File:       configFile,
			Field:      field,
			Suggestion: "Point 'dir' at a directory.",
		})
	}

	return issues
}

// validateImport validates a single import file path.
func validateImport(cmdName, importPath string, optional bool, configFile, currentVersion string) []ValidationIssue {
	var issues []ValidationIssue

	// loadConfigSet reports a file that exists but can't be loaded.
	if !importIsMissing(importPath, configFile) {
		return issues
	}

	if optional {
		if !VersionSupports(currentVersion, featureOptionalImports) {
			issues = append(issues, ValidationIssue{
				Type:            issueTypeVersionMismatch,
				Severity:        severityError,
				Message:         fmt.Sprintf("Import file '%s' not found for command '%s'. This file is marked as optional but your Ahoy version doesn't support optional imports.", importPath, cmdName),
				File:            configFile,
				Field:           fmt.Sprintf("commands.%s.imports", cmdName),
				Feature:         featureOptionalImports,
				RequiredVersion: FeatureSupport[featureOptionalImports],
				CurrentVersion:  currentVersion,
				Suggestion:      fmt.Sprintf("Either upgrade Ahoy to %s+, create the missing file '%s', or remove 'optional: true'", FeatureSupport[featureOptionalImports], importPath),
			})
		} else {
			issues = append(issues, ValidationIssue{
				Type:     issueTypeMissingFile,
				Severity: severityInfo,
				Message:  fmt.Sprintf("Optional import file '%s' not found for command '%s' (this is OK)", importPath, cmdName),
				File:     configFile,
				Field:    fmt.Sprintf("commands.%s.imports", cmdName),
			})
		}
	} else {
		// Missing required imports are reported as warnings - getSubCommands handles them gracefully.
		issues = append(issues, ValidationIssue{
			Type:       issueTypeMissingFile,
			Severity:   severityWarning,
			Message:    fmt.Sprintf("Import file '%s' not found for command '%s' (will be skipped)", importPath, cmdName),
			File:       configFile,
			Field:      fmt.Sprintf("commands.%s.imports", cmdName),
			Suggestion: fmt.Sprintf("Create the file '%s' or mark the import as 'optional: true'", importPath),
		})
	}

	return issues
}

// validateEnvFile validates that an environment file exists.
func validateEnvFile(cmdName string, envFile EnvFile, configFile string) []ValidationIssue {
	var issues []ValidationIssue

	// An entry marked optional is expected to come and go, so its absence is
	// not worth reporting. That is the whole point of the marker.
	if envFile.Optional {
		return issues
	}

	configDir := filepath.Dir(configFile)
	fullPath := expandPath(envFile.Path, configDir)

	if !fileExists(fullPath) {
		issues = append(issues, ValidationIssue{
			Type:     issueTypeMissingFile,
			Severity: severityWarning,
			Message:  fmt.Sprintf("Environment file '%s' not found for command '%s'. The command will run with those variables unset.", envFile.Path, cmdName),
			File:     configFile,
			Field:    fmt.Sprintf("commands.%s.env", cmdName),
			Suggestion: fmt.Sprintf("Create the file '%s', remove it from the configuration, or mark it 'optional: true' if it is meant to be absent",
				envFile.Path),
		})
	}

	return issues
}

// ConfigReport contains comprehensive diagnostic information about an Ahoy configuration.
type ConfigReport struct {
	ConfigFile       string
	ConfigExists     bool
	ConfigValid      bool
	ParseError       string // populated when ConfigValid is false; contains the raw parse error
	APIVersion       string
	AhoyVersion      string
	ValidationResult ValidationResult
	EnvFiles         []EnvFileStatus
	ImportFiles      []ImportFileStatus
	Recommendations  []string
}

// EnvFileStatus represents the status of an environment file.
type EnvFileStatus struct {
	Path     string
	Exists   bool
	Global   bool
	Optional bool
	// ImportedFrom is the imported file that lists it, or empty for the main
	// config.
	ImportedFrom string
}

// ImportFileStatus represents the status of an import file.
type ImportFileStatus struct {
	Path     string
	Exists   bool
	Optional bool
	Command  string
	// ImportedFrom is the imported file that lists it, or empty for the main
	// config.
	ImportedFrom string
}

// RunConfigValidate performs comprehensive diagnostics on the Ahoy configuration.
func RunConfigValidate(configFile string) ConfigReport {
	result := ConfigReport{
		ConfigFile:      configFile,
		AhoyVersion:     GetAhoyVersion(),
		EnvFiles:        []EnvFileStatus{},
		ImportFiles:     []ImportFileStatus{},
		Recommendations: []string{},
	}

	// A config that exists but can't be read is reported with the reason.
	_, err := os.Stat(configFile)
	result.ConfigExists = !os.IsNotExist(err)
	if !result.ConfigExists {
		result.Recommendations = append(result.Recommendations, "Create a .ahoy.yml file using 'ahoy config init'")
		return result
	}

	config, err := getConfig(configFile)
	result.APIVersion = config.AhoyAPI
	if err != nil {
		result.ConfigValid = false
		result.ParseError = err.Error()
		result.Recommendations = append(result.Recommendations, "Fix the configuration file: "+err.Error())
		return result
	}

	result.ConfigValid = true

	set := loadConfigSet(config, configFile)
	result.ValidationResult = validateConfigSet(set)
	// Duplicate keys are reported for the file named on the command line only:
	// across files "last in wins" is the documented behaviour of imports, so a
	// name defined in the main file and in an import is not a duplicate.
	duplicates := duplicateCommandNames(configFile)
	if len(duplicates) > 0 {
		result.ValidationResult.Issues = append(duplicates, result.ValidationResult.Issues...)
		result.ValidationResult.HasError = true
	}
	for _, source := range set.sources {
		for _, envFile := range checkEnvironmentFiles(source.config, configFile) {
			envFile.ImportedFrom = source.importPath
			result.EnvFiles = append(result.EnvFiles, envFile)
		}
		for _, importFile := range checkImportFiles(source.config, configFile) {
			importFile.ImportedFrom = source.importPath
			result.ImportFiles = append(result.ImportFiles, importFile)
		}
	}
	result.Recommendations = generateRecommendations(result)

	return result
}

// configMarksAnEnvFileOptional reports whether any env entry, global or
// command-level, uses the mapping form to mark a file optional.
func configMarksAnEnvFileOptional(config Config) bool {
	for _, envFile := range config.Env {
		if envFile.Optional {
			return true
		}
	}
	for _, cmd := range config.Commands {
		for _, envFile := range cmd.Env {
			if envFile.Optional {
				return true
			}
		}
	}
	return false
}

// checkEnvironmentFiles checks the status of all environment files referenced in the config.
func checkEnvironmentFiles(config Config, configFile string) []EnvFileStatus {
	var envFiles []EnvFileStatus
	configDir := filepath.Dir(configFile)

	for _, envFile := range config.Env {
		fullPath := expandPath(envFile.Path, configDir)
		envFiles = append(envFiles, EnvFileStatus{
			Path:     envFile.Path,
			Exists:   fileExists(fullPath),
			Global:   true,
			Optional: envFile.Optional,
		})
	}

	for _, cmdName := range sortedCommandNames(config) {
		for _, envFile := range config.Commands[cmdName].Env {
			fullPath := expandPath(envFile.Path, configDir)
			envFiles = append(envFiles, EnvFileStatus{
				Path:     envFile.Path,
				Exists:   fileExists(fullPath),
				Global:   false,
				Optional: envFile.Optional,
			})
		}
	}

	return envFiles
}

// checkImportFiles checks the status of all import files referenced in the config.
func checkImportFiles(config Config, configFile string) []ImportFileStatus {
	var importFiles []ImportFileStatus

	for _, cmdName := range sortedCommandNames(config) {
		cmd := config.Commands[cmdName]
		for _, importPath := range cmd.Imports {
			importFiles = append(importFiles, ImportFileStatus{
				Path:     importPath,
				Exists:   !importIsMissing(importPath, configFile),
				Optional: cmd.Optional,
				Command:  cmdName,
			})
		}
	}

	return importFiles
}

// generateRecommendations generates actionable recommendations from diagnostic results.
func generateRecommendations(result ConfigReport) []string {
	var recommendations []string

	for _, issue := range result.ValidationResult.Issues {
		if issue.Type == issueTypeVersionMismatch && issue.Severity == severityError {
			recommendations = append(recommendations, "Upgrade Ahoy to the latest version for full feature support")
			break
		}
	}

	for _, importFile := range result.ImportFiles {
		if !importFile.Exists && !importFile.Optional {
			recommendations = append(recommendations, "Create missing import files or mark them as optional")
			break
		}
	}

	missingEnvFiles := 0
	for _, envFile := range result.EnvFiles {
		if !envFile.Exists {
			missingEnvFiles++
		}
	}
	if missingEnvFiles > 0 {
		recommendations = append(recommendations, "Consider creating missing environment files or removing them from configuration")
	}

	for _, issue := range result.ValidationResult.Issues {
		if issue.Type == issueTypeVersionMismatch && issue.Severity == severityWarning {
			recommendations = append(recommendations, "Consider upgrading to a newer Ahoy version for better support of advanced features")
			break
		}
	}

	if len(result.ValidationResult.Issues) == 0 && len(recommendations) == 0 {
		recommendations = append(recommendations, "Configuration looks good! No issues found.")
	}

	return recommendations
}

// inImportedFile returns " in <file>" for the report when file is an imported
// one, and nothing when it is the main config.
func inImportedFile(file, mainFile string) string {
	if file == mainFile {
		return ""
	}
	return " in " + file
}

// PrintConfigReport prints a comprehensive diagnostic report to stdout.
func PrintConfigReport(result ConfigReport) {
	// The report quotes config values, so keep their control characters from
	// reaching the terminal (see display.go).
	out := displayWriter{out: os.Stdout}

	fmt.Fprintln(out, "Ahoy Configuration Validator")
	fmt.Fprintln(out, "========================")
	fmt.Fprintln(out)

	fmt.Fprintf(out, "📁 Configuration file: %s ", result.ConfigFile)
	if result.ConfigExists {
		fmt.Fprintln(out, "✅ (found)")
	} else {
		fmt.Fprintln(out, "❌ (not found)")
		fmt.Fprintln(out)
		fmt.Fprintln(out, "💡 Run 'ahoy config init' to create a new configuration file")
		return
	}

	// The version is unknown when the file can't be read.
	switch result.APIVersion {
	case "":
	case "v2":
		fmt.Fprintln(out, "📋 API Version: v2 ✅ (supported)")
	default:
		fmt.Fprintf(out, "📋 API Version: %s ❌ (unsupported)\n", result.APIVersion)
	}

	fmt.Fprintf(out, "🔧 Ahoy Version: %s\n", result.AhoyVersion)

	if result.ConfigValid {
		fmt.Fprintln(out, "✅ Syntax: Valid YAML")
	} else {
		fmt.Fprintln(out, "❌ The configuration can't be loaded:")
		fmt.Fprintf(out, "   %s\n", result.ParseError)
	}

	fmt.Fprintln(out)

	if len(result.ValidationResult.Issues) > 0 {
		fmt.Fprintln(out, "🔍 Issues Found:")
		fmt.Fprintln(out)

		for i, issue := range result.ValidationResult.Issues {
			fmt.Fprintf(out, "%d. ", i+1)
			switch issue.Severity {
			case severityError:
				fmt.Fprintf(out, "❌ %s\n", issue.Message)
			case severityWarning:
				fmt.Fprintf(out, "⚠️  %s\n", issue.Message)
			case severityInfo:
				fmt.Fprintf(out, "ℹ️  %s\n", issue.Message)
			}

			if issue.Field != "" {
				fmt.Fprintf(out, "   📍 Location: %s%s\n", issue.Field, inImportedFile(issue.File, result.ConfigFile))
			}
			if issue.RequiredVersion != "" {
				fmt.Fprintf(out, "   📦 Required Version: %s (current: %s)\n", issue.RequiredVersion, issue.CurrentVersion)
			}
			if issue.Suggestion != "" {
				fmt.Fprintf(out, "   💡 Fix: %s\n", issue.Suggestion)
			}
			fmt.Fprintln(out)
		}
	} else if result.ConfigValid {
		fmt.Fprintln(out, "✅ No validation issues found")
		fmt.Fprintln(out)
	}

	if len(result.EnvFiles) > 0 {
		fmt.Fprintln(out, "🌍 Environment Files:")
		for _, envFile := range result.EnvFiles {
			scope := "command-specific"
			if envFile.Global {
				scope = "global"
			}
			scope += inImportedFile(envFile.ImportedFrom, "")
			switch {
			case envFile.Exists:
				fmt.Fprintf(out, "   ✅ %s (%s)\n", envFile.Path, scope)
			case envFile.Optional:
				fmt.Fprintf(out, "   ➖ %s (%s) - missing, marked optional\n", envFile.Path, scope)
			default:
				fmt.Fprintf(out, "   ❌ %s (%s) - missing\n", envFile.Path, scope)
			}
		}
		fmt.Fprintln(out)
	}

	if len(result.ImportFiles) > 0 {
		fmt.Fprintln(out, "📥 Import Files:")
		for _, importFile := range result.ImportFiles {
			status := "required"
			if importFile.Optional {
				status = "optional"
			}
			command := importFile.Command + inImportedFile(importFile.ImportedFrom, "")
			if importFile.Exists {
				fmt.Fprintf(out, "   ✅ %s (%s, command: %s)\n", importFile.Path, status, command)
			} else if importFile.Optional {
				fmt.Fprintf(out, "   ⚠️  %s (%s, command: %s) - missing but OK\n", importFile.Path, status, command)
			} else {
				fmt.Fprintf(out, "   ❌ %s (%s, command: %s) - missing\n", importFile.Path, status, command)
			}
		}
		fmt.Fprintln(out)
	}

	if len(result.Recommendations) > 0 {
		fmt.Fprintln(out, "💡 Recommendations:")
		for i, rec := range result.Recommendations {
			fmt.Fprintf(out, "%d. %s\n", i+1, rec)
		}
		fmt.Fprintln(out)
	}

	if !result.ConfigValid || result.ValidationResult.HasError {
		fmt.Fprintln(out, "❌ Configuration has errors that need to be fixed")
	} else if len(result.ValidationResult.Issues) > 0 {
		fmt.Fprintln(out, "⚠️  Configuration has warnings but should work")
	} else {
		fmt.Fprintln(out, "✅ Configuration looks great!")
	}
}

// duplicateCommandNames reports command names defined more than once in the
// commands mapping. yaml.v2 decodes a duplicate key without a word and keeps the
// last value, so the earlier definition disappears silently; YAML forbids the
// duplicate in the first place, which is why this is an error rather than a
// warning. The check reads the file again instead of the decoded Config, because
// by then the duplicate is already gone.
func duplicateCommandNames(configFile string) []ValidationIssue {
	data, err := os.ReadFile(configFile)
	if err != nil {
		return nil // a missing or unreadable file is reported by the caller
	}

	var root yaml.MapSlice
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil // a syntax error is reported by the caller
	}

	var commands yaml.MapSlice
	for _, item := range root {
		key, ok := item.Key.(string)
		if !ok || key != "commands" {
			continue
		}
		encoded, err := yaml.Marshal(item.Value)
		if err != nil {
			return nil
		}
		if err := yaml.Unmarshal(encoded, &commands); err != nil {
			return nil
		}
		break
	}

	seen := make(map[string]int, len(commands))
	reported := make(map[string]bool, len(commands))
	issues := make([]ValidationIssue, 0)
	for _, item := range commands {
		name, ok := item.Key.(string)
		if !ok {
			continue
		}
		seen[name]++
		if seen[name] < 2 || reported[name] {
			continue
		}
		reported[name] = true
		issues = append(issues, ValidationIssue{
			Type:       issueTypeDuplicateCommand,
			Severity:   severityError,
			Message:    fmt.Sprintf("Command '%s' is defined more than once; only the last definition is used and the others are lost.", name),
			File:       configFile,
			Field:      "commands." + name,
			Suggestion: "Remove the duplicate definition or give each command a distinct name.",
		})
	}

	return issues
}

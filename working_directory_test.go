package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEntrypointExecutable(t *testing.T) {
	configDir := t.TempDir()
	absolute := filepath.Join(configDir, "bin", "run")
	tests := []struct {
		name       string
		executable string
		want       string
	}{
		{"bare name", "bash", "bash"},
		{"absolute", absolute, absolute},
		{"unix-style absolute", "/usr/bin/env", "/usr/bin/env"},
		{"relative", "./scripts/run.sh", filepath.Join(configDir, "scripts", "run.sh")},
		{"relative without dot", "scripts/run.sh", filepath.Join(configDir, "scripts", "run.sh")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := entrypointExecutable(tt.executable, configDir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("entrypointExecutable(%q) = %q, want %q", tt.executable, got, tt.want)
			}
		})
	}
}

func TestRelativeInvocationDir(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	theme := filepath.Join(project, "web", "my theme")
	sibling := filepath.Join(root, "sibling")
	dotted := filepath.Join(project, "..hidden")
	for _, dir := range []string{theme, sibling, dotted} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name          string
		invocationDir string
		want          string
	}{
		{"project root", project, "."},
		{"subdirectory", theme, "web/my theme"},
		{"outside the project", sibling, "../sibling"},
		{"name starting with dots", dotted, "..hidden"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := relativeInvocationDir(project, tt.invocationDir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("relativeInvocationDir(%q) = %q, want %q", tt.invocationDir, got, tt.want)
			}
		})
	}
}

func TestValidateCommandDir(t *testing.T) {
	project := t.TempDir()
	configFile := filepath.Join(project, ".ahoy.yml")
	if err := os.WriteFile(configFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(project, "web"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		command Command
		version string
		want    []string
	}{
		{"unset", Command{Cmd: "true"}, "v3.0.0", nil},
		{"existing", Command{Cmd: "true", Dir: "web"}, "v3.2.0", nil},
		{"missing", Command{Cmd: "true", Dir: "absent"}, "v3.2.0", []string{issueTypeMissingFile}},
		{"a file", Command{Cmd: "true", Dir: ".ahoy.yml"}, "v3.2.0", []string{issueTypeMissingFile}},
		{"imports only", Command{Imports: []string{"a.yml"}, Dir: "web"}, "v3.2.0", []string{issueTypeIgnoredField}},
		{"older version", Command{Cmd: "true", Dir: "web"}, "v3.1.0", []string{issueTypeVersionMismatch}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			issues := validateCommandDir("build", tt.command, configFile, tt.version)
			if len(issues) != len(tt.want) {
				t.Fatalf("got %d issues %+v, want %v", len(issues), issues, tt.want)
			}
			for i, issue := range issues {
				if issue.Type != tt.want[i] || issue.Severity != severityWarning {
					t.Errorf("issue %d = %s (%s), want %s (%s)", i, issue.Type, issue.Severity, tt.want[i], severityWarning)
				}
			}
		})
	}
}

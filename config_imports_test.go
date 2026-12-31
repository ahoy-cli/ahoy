package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// writeConfigs writes files into a new directory and returns the path of its
// .ahoy.yml.
func writeConfigs(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, ".ahoy.yml")
}

// checkIssues compares a report's issues, each written as "type file field",
// with the ones a test expects.
func checkIssues(t *testing.T, report ConfigReport, want []string, hasError bool) {
	t.Helper()
	var got []string
	for _, issue := range report.ValidationResult.Issues {
		file := issue.File
		if file == report.ConfigFile {
			file = ".ahoy.yml"
		}
		got = append(got, issue.Type+" "+file+" "+issue.Field)
	}
	if !slices.Equal(got, want) {
		t.Errorf("issues = %q, want %q", got, want)
	}
	if report.ValidationResult.HasError != hasError {
		t.Errorf("HasError = %v, want %v", report.ValidationResult.HasError, hasError)
	}
}

func TestValidationChecksImportedFiles(t *testing.T) {
	const mainConfig = "ahoyapi: v2\ncommands:\n  tools:\n    imports: [sub/a.yml]\n"
	tests := []struct {
		name  string
		files map[string]string
		// want lists each issue as "type file field".
		want     []string
		hasError bool
	}{
		{
			name: "problem in an imported command",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  build:\n    dir: absent\n    cmd: pwd\n",
			},
			want: []string{"missing_file sub/a.yml commands.build.dir"},
		},
		{
			name: "problem in a nested import, with paths from the main config",
			files: map[string]string{
				".ahoy.yml":      mainConfig,
				"sub/a.yml":      "ahoyapi: v2\ncommands:\n  more:\n    imports: [sub/b.yml]\n",
				"sub/b.yml":      "ahoyapi: v2\ncommands:\n  build:\n    env: [main.env, nested.env]\n    cmd: pwd\n",
				"main.env":       "A=1\n",
				"sub/nested.env": "A=1\n",
			},
			want: []string{"missing_file sub/b.yml commands.build.env"},
		},
		{
			name: "file imported twice is reported once",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  one:\n    imports: [sub/a.yml]\n  two:\n    imports: [./sub/a.yml]\n",
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  build:\n    dir: absent\n    cmd: pwd\n",
			},
			want: []string{"missing_file sub/a.yml commands.build.dir"},
		},
		{
			name: "circular import",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  back:\n    imports: [.ahoy.yml, sub/a.yml, sub/b.yml]\n",
				"sub/b.yml": "ahoyapi: v2\ncommands:\n  build:\n    cmd: pwd\n",
			},
		},
		{
			name: "circular import with no other commands",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  back:\n    imports: [.ahoy.yml, sub/a.yml]\n",
			},
			want:     []string{"no_commands sub/a.yml commands.back.imports"},
			hasError: true,
		},
		{
			name:  "no import exists",
			files: map[string]string{".ahoy.yml": mainConfig},
			want: []string{
				"missing_file .ahoy.yml commands.tools.imports",
				"no_commands .ahoy.yml commands.tools.imports",
			},
			hasError: true,
		},
		{
			name: "some imports exist",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  tools:\n    imports: [absent.yml, sub/a.yml]\n",
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  build:\n    cmd: pwd\n",
			},
			want: []string{"missing_file .ahoy.yml commands.tools.imports"},
		},
		{
			name: "no optional import exists",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  tools:\n    optional: true\n    imports: [absent.yml]\n",
			},
			want: []string{"missing_file .ahoy.yml commands.tools.imports"},
		},
		{
			name: "commands that are defined incorrectly",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  both:\n    cmd: pwd\n    imports: [sub/a.yml]\n  empty:\n    imports: []\n  tools:\n    imports: [sub/a.yml]\n  twice:\n    imports: [sub/a.yml]\n",
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  neither:\n    usage: Nothing to run\n",
			},
			want: []string{
				"invalid_command .ahoy.yml commands.both",
				"invalid_command .ahoy.yml commands.empty",
				"invalid_command sub/a.yml commands.neither",
			},
			hasError: true,
		},
		{
			name: "imported commands that are all ignored for their names",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  \"a\\eb\":\n    cmd: pwd\n",
			},
			want: []string{"unsafe_name sub/a.yml commands.a\\x1bb"},
		},
		{
			name: "imported file that can't be loaded",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands: [\n",
			},
			want: []string{
				"invalid_import .ahoy.yml commands.tools.imports",
				"no_commands .ahoy.yml commands.tools.imports",
			},
			hasError: true,
		},
		{
			name: "import that is a directory",
			files: map[string]string{
				".ahoy.yml":       mainConfig,
				"sub/a.yml/b.yml": "",
			},
			want: []string{
				"invalid_import .ahoy.yml commands.tools.imports",
				"no_commands .ahoy.yml commands.tools.imports",
			},
			hasError: true,
		},
		{
			name: "reserved names are allowed in an imported file",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  config:\n    aliases: [help]\n    cmd: pwd\n",
			},
		},
		{
			name: "imports of an ignored command aren't read",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  config:\n    imports: [sub/a.yml]\n",
				"sub/a.yml": "ahoyapi: v2\ncommands: [\n",
			},
			want: []string{"reserved_name .ahoy.yml commands.config"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configFile := writeConfigs(t, tt.files)
			report := RunConfigValidate(configFile)
			checkIssues(t, report, tt.want, tt.hasError)
		})
	}
}

func TestValidationReportsInaccessibleImport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't use Unix directory permissions.")
	}
	if os.Geteuid() == 0 {
		t.Skip("Root can open any directory.")
	}
	configFile := writeConfigs(t, map[string]string{
		".ahoy.yml":     "ahoyapi: v2\ncommands:\n  tools:\n    optional: true\n    imports: [private/a.yml, b.yml]\n",
		"private/a.yml": "ahoyapi: v2\ncommands:\n  one:\n    cmd: pwd\n",
		"b.yml":         "ahoyapi: v2\ncommands:\n  two:\n    cmd: pwd\n",
	})
	private := filepath.Join(filepath.Dir(configFile), "private")
	if err := os.Chmod(private, 0); err != nil {
		t.Fatal(err)
	}
	// Restore access so the test directory can be removed.
	t.Cleanup(func() {
		if err := os.Chmod(private, 0o700); err != nil {
			t.Error(err)
		}
	})

	checkIssues(t, RunConfigValidate(configFile), []string{"invalid_import .ahoy.yml commands.tools.imports"}, true)
}

func TestGetConfigReportsWhyAFileCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	const notFound = "couldn't be found"

	_, err := getConfig(filepath.Join(dir, "absent.yml"))
	if err == nil || !strings.Contains(err.Error(), notFound) {
		t.Errorf("missing file: error = %v, want it to contain %q", err, notFound)
	}

	// Reading a directory fails on every platform.
	_, err = getConfig(dir)
	if err == nil || strings.Contains(err.Error(), notFound) {
		t.Errorf("directory: error = %v, want the read error", err)
	}
}

func TestValidationFollowsSymlinksInImportPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows resolves '..' before following links.")
	}
	configFile := writeConfigs(t, map[string]string{
		"project/a.yml":        "ahoyapi: v2\ncommands:\n  one:\n    cmd: pwd\n",
		"outside/a.yml":        "ahoyapi: v2\ncommands: [\n",
		"outside/sub/.gitkeep": "",
	})
	root := filepath.Dir(configFile)
	project := filepath.Join(root, "project")
	if err := os.Symlink(filepath.Join(root, "outside", "sub"), filepath.Join(project, "link")); err != nil {
		t.Fatal(err)
	}
	// Only an absolute path keeps its '..', so filepath.Join can't build this.
	throughLink := project + "/link/../a.yml"
	config := "ahoyapi: v2\ncommands:\n  tools:\n    imports: [a.yml, '" + throughLink + "']\n"
	configFile = filepath.Join(project, ".ahoy.yml")
	if err := os.WriteFile(configFile, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	checkIssues(t, RunConfigValidate(configFile), []string{"invalid_import .ahoy.yml commands.tools.imports"}, true)
}

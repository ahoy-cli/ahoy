package main

import (
	"os"
	"path/filepath"
	"slices"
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
				"sub/a.yml": "ahoyapi: v2\ncommands:\n  back:\n    imports: [.ahoy.yml, sub/a.yml]\n",
			},
		},
		{
			name: "imported file that can't be loaded",
			files: map[string]string{
				".ahoy.yml": mainConfig,
				"sub/a.yml": "ahoyapi: v2\ncommands: [\n",
			},
			want:     []string{"invalid_import .ahoy.yml commands.tools.imports"},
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
			var got []string
			for _, issue := range report.ValidationResult.Issues {
				file := issue.File
				if file == configFile {
					file = ".ahoy.yml"
				}
				got = append(got, issue.Type+" "+file+" "+issue.Field)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("issues = %q, want %q", got, tt.want)
			}
			if report.ValidationResult.HasError != tt.hasError {
				t.Errorf("HasError = %v, want %v", report.ValidationResult.HasError, tt.hasError)
			}
		})
	}
}

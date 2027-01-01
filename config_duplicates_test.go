package main

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestDuplicateCommandNames(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   []string
	}{
		{
			name:   "no duplicates",
			config: "commands:\n  a:\n    cmd: pwd\n  b:\n    cmd: pwd\n",
		},
		{
			name:   "no commands",
			config: "ahoyapi: v2\n",
		},
		{
			name:   "each name once, in order",
			config: "commands:\n  b: {cmd: one}\n  a: {cmd: one}\n  b: {cmd: two}\n  a: {cmd: two}\n  b: {cmd: three}\n",
			want:   []string{"a", "b"},
		},
		{
			name:   "empty definitions",
			config: "commands:\n  a:\n  a:\n",
			want:   []string{"a"},
		},
		{
			name:   "unquoted numbers and booleans",
			config: "commands:\n  123: {cmd: one}\n  123: {cmd: two}\n  yes: {cmd: one}\n  yes: {cmd: two}\n",
			want:   []string{"123", "yes"},
		},
		{
			name:   "quoted null and tilde",
			config: "commands:\n  \"null\": {cmd: one}\n  \"null\": {cmd: two}\n  \"~\": {cmd: one}\n  \"~\": {cmd: two}\n",
			want:   []string{"null", "~"},
		},
		{
			name:   "null names, which can't be run",
			config: "commands:\n  null: {cmd: one}\n  null: {cmd: two}\n",
		},
		{
			name:   "quoted and unquoted forms of a name",
			config: "commands:\n  123: {cmd: one}\n  \"123\": {cmd: two}\n",
			want:   []string{"123"},
		},
		{
			name:   "different names with the same YAML value",
			config: "commands:\n  yes: {cmd: one}\n  true: {cmd: two}\n  1: {cmd: one}\n  01: {cmd: two}\n",
		},
		{
			name:   "two commands blocks",
			config: "commands:\n  a: {cmd: one}\n  b: {cmd: one}\ncommands:\n  a: {cmd: two}\n",
			want:   []string{"a"},
		},
		{
			name:   "value that only a stricter reader rejects",
			config: "ignored: !!int nope\ncommands:\n  a: {cmd: one}\n  a: {cmd: two}\n",
			want:   []string{"a"},
		},
		{
			name:   "override of a merged command",
			config: "x-base: &base\n  a: {cmd: one}\ncommands:\n  <<: *base\n  a: {cmd: two}\n",
		},
		{
			name:   "override of a command merged at the top level",
			config: "x-base: &base\n  commands:\n    a: {cmd: one}\n<<: *base\ncommands:\n  a: {cmd: two}\n",
		},
		{
			name:   "two merge keys",
			config: "x-a: &a\n  a: {cmd: one}\ncommands:\n  <<: *a\n  <<: *a\n",
		},
		{
			name:   "duplicate beside a merge key",
			config: "x-base: &base\n  a: {cmd: one}\ncommands:\n  <<: *base\n  b: {cmd: one}\n  b: {cmd: two}\n",
			want:   []string{"b"},
		},
		{
			name:   "merge keys in a one-line block",
			config: "x-a: &a {a: {cmd: one}}\nx-b: &b {b: {cmd: one}}\ncommands: {<<: *a, <<: *b, a: {cmd: two}, b: {cmd: two}}\n",
		},
		{
			name:   "names that look like a merge key",
			config: "commands:\n  build<<: {cmd: one}\n  build«: {cmd: two}\n  build <<: {cmd: three}\n",
		},
		{
			name:   "duplicates of names that look like a merge key",
			config: "commands:\n  «: {cmd: one}\n  «: {cmd: two}\n  a<<: {cmd: one}\n  a<<: {cmd: two}\n  b <<: {cmd: one}\n  b <<: {cmd: two}\n",
			want:   []string{"a<<", "b <<", "«"},
		},
		{
			name:   "duplicate key inside a command",
			config: "commands:\n  a:\n    cmd: one\n    cmd: two\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configFile := writeConfigs(t, map[string]string{".ahoy.yml": "ahoyapi: v2\n" + tt.config})
			if _, err := getConfig(configFile); err != nil {
				t.Fatalf("Ahoy can't load the test config: %v", err)
			}
			got, err := duplicateCommandNames(configFile)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("duplicates = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDuplicateCommandNamesReportsUnreadableFile(t *testing.T) {
	if _, err := duplicateCommandNames(filepath.Join(t.TempDir(), "absent.yml")); err == nil {
		t.Error("expected an error for a file that can't be read")
	}
}

func TestValidationReportsFailedDuplicateCheck(t *testing.T) {
	set := configSet{
		mainFile: filepath.Join(t.TempDir(), "absent.yml"),
		sources:  []configSource{{}},
	}
	set.addDuplicateCommands()
	if len(set.issues) != 1 || set.issues[0].Severity != severityWarning {
		t.Errorf("issues = %+v, want one warning", set.issues)
	}
}

func TestValidationChecksDuplicatesInEachFile(t *testing.T) {
	const twice = "ahoyapi: v2\ncommands:\n  build: {cmd: one}\n  build: {cmd: two}\n"
	tests := []struct {
		name     string
		files    map[string]string
		want     []string
		hasError bool
	}{
		{
			name: "imported file",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  tools:\n    imports: [sub/a.yml]\n",
				"sub/a.yml": twice,
			},
			want:     []string{"duplicate_command sub/a.yml commands.build"},
			hasError: true,
		},
		{
			name: "same name in different files",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  build:\n    cmd: pwd\n  tools:\n    imports: [a.yml, b.yml]\n",
				"a.yml":     "ahoyapi: v2\ncommands:\n  build:\n    cmd: pwd\n",
				"b.yml":     "ahoyapi: v2\ncommands:\n  build:\n    cmd: pwd\n",
			},
		},
		{
			name: "reserved name that Ahoy ignores",
			files: map[string]string{
				".ahoy.yml": "ahoyapi: v2\ncommands:\n  config: {cmd: one}\n  config: {cmd: two}\n",
			},
			want: []string{"reserved_name .ahoy.yml commands.config"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report := RunConfigValidate(writeConfigs(t, tt.files))
			checkIssues(t, report, tt.want, tt.hasError)
		})
	}
}

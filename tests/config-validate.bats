#!/usr/bin/env bats

setup() {
  export TEST_TEMP_DIR=$(mktemp -d)
  export ORIGINAL_DIR=$(pwd)
  cd "$TEST_TEMP_DIR"
}

teardown() {
  cd "$ORIGINAL_DIR"
  rm -rf "$TEST_TEMP_DIR"
}

@test "ahoy config validate shows help" {
  run "$ORIGINAL_DIR/ahoy" config validate --help
  [ "$status" -eq 0 ]
  [[ "$output" =~ "NAME:" ]]
  [[ "$output" =~ "ahoy config validate" ]]
  [[ "$output" =~ "Validate and diagnose an Ahoy configuration file." ]]
}

@test "ahoy config validate warns when no config file exists" {
  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 0 ]
  [[ "$output" =~ "Warning: No .ahoy.yml file found" ]]
  [[ "$output" =~ "ahoy config init" ]]
}

@test "ahoy config validate succeeds with valid config" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
usage: Test configuration
commands:
  test:
    usage: Test command
    cmd: echo "test"
  hello:
    usage: Say hello
    cmd: echo "Hello, World!"
EOF

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 0 ]
  [[ "$output" =~ "Ahoy Configuration Validator" ]]
  [[ "$output" =~ "API Version: v2" ]]
  [[ "$output" =~ "No validation issues found" ]]
  [[ "$output" =~ "Configuration looks great!" ]]
}

@test "ahoy config validate detects invalid YAML syntax" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
commands:
  test:
    cmd: echo "test"
    invalid_yaml: [unclosed array
EOF

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 1 ]
  [[ "$output" == *"The configuration can't be loaded"*"yaml:"* ]]
  [[ "$output" == *"Configuration has errors that need to be fixed"* ]]
  [[ "$output" != *"looks great"* ]]
}

@test "ahoy config validate detects wrong API version" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v1
usage: Test configuration
commands:
  test:
    usage: Test command
    cmd: echo test
EOF

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 1 ]
  [[ "$output" == *"API Version: v1 ❌ (unsupported)"* ]]
  [[ "$output" == *"Ahoy only supports API version"* ]]
  [[ "$output" == *"Configuration has errors that need to be fixed"* ]]
}

@test "ahoy config validate checks environment files" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
env:
  - .env
  - .env.local
commands:
  test:
    usage: Test command
    cmd: echo "test"
    env:
      - .env.command
EOF

  echo "TEST=value" > .env

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 0 ]
  [[ "$output" =~ "Environment Files:" ]]
  [[ "$output" =~ ".env" ]]
  [[ "$output" =~ "missing" ]]
  [[ "$output" =~ "Consider creating missing environment files" ]]
}

@test "ahoy config validate checks import files" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
commands:
  test1:
    usage: Test command 1
    imports:
      - import1.ahoy.yml
      - import2.ahoy.yml
  test2:
    usage: Test command 2
    imports:
      - import3.ahoy.yml
    optional: true
EOF

  cat > import1.ahoy.yml <<'EOF'
ahoyapi: v2
commands:
  imported:
    cmd: echo "imported"
EOF

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 0 ]
  [[ "$output" =~ "Import Files:" ]]
  [[ "$output" =~ "import1.ahoy.yml" ]]
  [[ "$output" =~ "import2.ahoy.yml" ]]
  [[ "$output" =~ "missing" ]]
  [[ "$output" =~ "Create missing import files" ]]
}

@test "ahoy config validate can be called with -f to specify config file" {
  run "$ORIGINAL_DIR/ahoy" -f "$ORIGINAL_DIR/testdata/simple.ahoy.yml" config validate
  [ "$status" -eq 0 ]
  [[ "$output" =~ "Ahoy Configuration Validator" ]]
  [[ "$output" =~ "Configuration looks great!" ]]
}

@test "ahoy config validate with simulate-version detects unsupported features" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
commands:
  test:
    usage: Test with alias
    cmd: echo test
    aliases:
      - t
EOF

  # command_aliases is a warning (not error), so exit code must be 0.
  run "$ORIGINAL_DIR/ahoy" --simulate-version v2.0.0 config validate
  [ "$status" -eq 0 ]
  [[ "$output" =~ "aliases" ]] || [[ "$output" =~ "warning" ]] || [[ "$output" =~ "Warning" ]]
}

@test "ahoy config validate exits 1 when simulate-version triggers error-severity issue" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
commands:
  fetch:
    usage: Fetch subcommands
    imports:
      - sub.ahoy.yml
    optional: true
EOF

  # optional_imports requires v2.2.0; v2.1.0 triggers an error-severity issue.
  run "$ORIGINAL_DIR/ahoy" --simulate-version v2.1.0 config validate
  [ "$status" -eq 1 ]
  [[ "$output" =~ "optional" ]]
}

@test "ahoy config validate checks the commands in imported files" {
  mkdir -p .ahoy
  cat > .ahoy.yml <<'YML'
ahoyapi: v2
commands:
  tools:
    imports: [./.ahoy/tools.ahoy.yml]
YML
  cat > .ahoy/tools.ahoy.yml <<'YML'
ahoyapi: v2
commands:
  build:
    dir: absent
    env: absent.env
    cmd: pwd
YML

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 0 ]
  [[ "$output" == *"Directory 'absent' for command 'build' can't be used"* ]]
  [[ "$output" == *"Location: commands.build.dir in ./.ahoy/tools.ahoy.yml"* ]]
  [[ "$output" == *"❌ absent.env (command-specific in ./.ahoy/tools.ahoy.yml) - missing"* ]]
}

@test "ahoy config validate exits 1 when an imported file can't be loaded" {
  cat > .ahoy.yml <<'YML'
ahoyapi: v2
commands:
  tools:
    imports: [good.ahoy.yml, broken.ahoy.yml]
YML
  printf 'ahoyapi: v2\ncommands:\n  ok:\n    cmd: pwd\n' > good.ahoy.yml
  printf 'ahoyapi: v2\ncommands: [\n' > broken.ahoy.yml

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 1 ]
  [[ "$output" == *"Import file 'broken.ahoy.yml' for command 'tools' can't be loaded"* ]]
}

@test "ahoy config validate prints its report for a config that stops Ahoy" {
  cat > .ahoy.yml <<'EOF'
ahoyapi: v2
commands:
  tools:
    imports: [absent.ahoy.yml]
  nothing:
    usage: Has no cmd
EOF

  run "$ORIGINAL_DIR/ahoy" --help
  [ "$status" -eq 1 ]

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 1 ]
  [[ "$output" == *"Command 'nothing' has neither 'cmd' or 'imports' set, so Ahoy can't start."* ]]
  [[ "$output" == *"Command 'tools' doesn't import any commands, so Ahoy can't start."* ]]
  [[ "$output" == *"Configuration has errors that need to be fixed"* ]]
}

@test "ahoy config init can replace a config that stops Ahoy" {
  printf 'ahoyapi: v2\ncommands: [\n' > .ahoy.yml

  run "$ORIGINAL_DIR/ahoy" config init <<< "n"
  [ "$status" -eq 0 ]
  [[ "$output" == *"Are you sure you wish to overwrite it"* ]]
}

@test "ahoy --help config still lists the config's commands" {
  printf 'ahoyapi: v2\ncommands:\n  build:\n    cmd: pwd\n' > .ahoy.yml

  run "$ORIGINAL_DIR/ahoy" --help config
  [ "$status" -eq 0 ]
  [[ "$output" == *"build"* ]]
}

@test "ahoy config validate exits 1 when a file defines a command twice" {
  cat > .ahoy.yml <<'YML'
ahoyapi: v2
commands:
  build:
    cmd: echo first
  build:
    cmd: echo second
  tools:
    imports: [tools.ahoy.yml]
YML
  printf 'ahoyapi: v2\ncommands:\n  123:\n    cmd: pwd\n  123:\n    cmd: ls\n' > tools.ahoy.yml

  run "$ORIGINAL_DIR/ahoy" build
  [ "$status" -eq 0 ]
  [ "$output" = "second" ]

  run "$ORIGINAL_DIR/ahoy" config validate
  [ "$status" -eq 1 ]
  [[ "$output" == *"Command 'build' is defined more than once"* ]]
  [[ "$output" == *"Command '123' is defined more than once"* ]]
  [[ "$output" == *"Location: commands.123 in tools.ahoy.yml"* ]]
}

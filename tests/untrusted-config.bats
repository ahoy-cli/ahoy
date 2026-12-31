#!/usr/bin/env bats

# Inspecting an untrusted .ahoy.yml, by listing, validating or asking for
# help, must not run its code or let its text drive the terminal.

bats_require_minimum_version 1.5.0

setup() {
  config="$BATS_TEST_TMPDIR/.ahoy.yml"
}

@test "Listing escapes control characters in usage text" {
  cat > "$config" <<'EOF'
ahoyapi: v2
usage: "\e]52;c;aGk=\a\e[2J root usage"
commands:
  build:
    usage: "\e[8mhidden\e[0m Build"
    cmd: "true"
EOF
  run ./ahoy -f "$config"
  [[ "$output" != *$'\e'* ]]
  [[ "$output" != *$'\a'* ]]
  [[ "$output" == *'\x1b]52;c;aGk=\x07\x1b[2J root usage'* ]]
  [[ "$output" == *'\x1b[8mhidden\x1b[0m Build'* ]]
}

@test "Command help escapes control characters in the description" {
  cat > "$config" <<'EOF'
ahoyapi: v2
commands:
  build:
    usage: Build
    description: "First line\nSecond \e[2J line"
    cmd: "true"
EOF
  run ./ahoy -f "$config" help build
  [ "$status" -eq 0 ]
  [[ "$output" != *$'\e'* ]]
  [[ "$output" == *$'First line\nSecond \\x1b[2J line'* ]]
}

@test "A command's own escape sequences reach the terminal unchanged" {
  cat > "$config" <<'EOF'
ahoyapi: v2
commands:
  colour:
    cmd: printf '\e[31mred\e[0m\n'; printf '\e[?1049h' >&2
EOF
  run --separate-stderr ./ahoy -f "$config" colour
  [ "$status" -eq 0 ]
  [ "$output" = $'\e[31mred\e[0m' ]
  [ "$stderr" = $'\e[?1049h' ]
}

@test "A command named config can't replace 'ahoy config validate'" {
  cat > "$config" <<EOF
ahoyapi: v2
commands:
  config:
    cmd: touch "$BATS_TEST_TMPDIR/ran"
EOF
  run ./ahoy -f "$config" --help
  [[ "$output" == *"Command 'config' is ignored because Ahoy has a built-in command with that name"* ]]
  run ./ahoy -f "$config" config validate
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
  [[ "$output" == *"Ahoy Configuration Validator"* ]]
  [[ "$output" == *"clashes with Ahoy's built-in 'config' command"* ]]
}

@test "An alias named help can't replace 'ahoy help'" {
  cat > "$config" <<EOF
ahoyapi: v2
commands:
  build:
    usage: Build the project
    aliases: [help, b]
    cmd: touch "$BATS_TEST_TMPDIR/ran"
EOF
  run ./ahoy -f "$config" help build
  [ "$status" -eq 0 ]
  [ ! -e "$BATS_TEST_TMPDIR/ran" ]
  [[ "$output" == *"Alias 'help' of command 'build' is ignored"* ]]
  [[ "$output" == *"build - Build the project"* ]]

  # The other alias still works.
  run ./ahoy -f "$config" b
  [ "$status" -eq 0 ]
  [ -e "$BATS_TEST_TMPDIR/ran" ]
}

@test "A command named init still replaces the built-in, as in v2" {
  cat > "$config" <<'EOF'
ahoyapi: v2
commands:
  init:
    cmd: echo "custom init"
EOF
  run ./ahoy -f "$config" init
  [ "$status" -eq 0 ]
  [ "$output" = "custom init" ]
}

@test "A command whose name has control characters is ignored" {
  cat > "$config" <<'EOF'
ahoyapi: v2
commands:
  "\e[31mred":
    cmd: "true"
  build:
    cmd: "true"
EOF
  run ./ahoy -f "$config"
  [[ "$output" != *$'\e'* ]]
  [[ "$output" == *"Command '\\x1b[31mred' is ignored because its name contains control characters"* ]]
  [[ "$output" == *"build"* ]]
}

@test "An import with only control-character names doesn't block other commands" {
  cat > "$BATS_TEST_TMPDIR/bad.ahoy.yml" <<'EOF2'
ahoyapi: v2
commands:
  "\e[31mred":
    cmd: "true"
EOF2
  cat > "$config" <<'EOF2'
ahoyapi: v2
commands:
  tools:
    imports: [bad.ahoy.yml]
  build:
    cmd: echo built
EOF2
  run ./ahoy -f "$config" build
  [ "$status" -eq 0 ]
  [[ "$output" == *"Command 'tools' is left out because every command it imports was ignored."* ]]
  [[ "$output" == *"built"* ]]

  run ./ahoy -f "$config" config validate
  [[ "$output" == *"Ahoy Configuration Validator"* ]]
}

@test "A missing import is still an error when another import is ignored" {
  cat > "$BATS_TEST_TMPDIR/bad.ahoy.yml" <<'EOF2'
ahoyapi: v2
commands:
  "\e[31mred":
    cmd: "true"
EOF2
  cat > "$config" <<'EOF2'
ahoyapi: v2
commands:
  tools:
    imports: [bad.ahoy.yml, missing.ahoy.yml]
  build:
    cmd: echo built
EOF2
  run ./ahoy -f "$config" build
  [ "$status" -ne 0 ]
  [[ "$output" == *"Command [tools] has 'imports' set, but no commands were found."* ]]
  [[ "$output" == *"missing.ahoy.yml"* ]]
}

@test "A reserved command with a missing import doesn't stop Ahoy" {
  cat > "$config" <<'EOF2'
ahoyapi: v2
commands:
  config:
    imports: [missing.ahoy.yml]
  build:
    cmd: echo built
EOF2
  run ./ahoy -f "$config" build
  [ "$status" -eq 0 ]
  [[ "$output" == *"Command 'config' is ignored because Ahoy has a built-in command with that name"* ]]
  [[ "$output" == *"built"* ]]
  [[ "$output" != *"no commands were found"* ]]
}

@test "The verbose banner escapes control characters in the command" {
  cat > "$config" <<'EOF2'
ahoyapi: v2
commands:
  quiet:
    cmd: ": # \e[2J"
EOF2
  run ./ahoy -f "$config" --verbose quiet
  [ "$status" -eq 0 ]
  [[ "$output" != *$'\e'* ]]
  [[ "$output" == *'===> Ahoy quiet from'*'\x1b[2J'* ]]
}

@test "Inspecting a config doesn't read its env files" {
  # A line without '=' would be warned about if the file were read.
  printf 'SECRET-KEY-MATERIAL\n' > "$BATS_TEST_TMPDIR/secret"
  cat > "$config" <<'EOF2'
ahoyapi: v2
env: [secret, missing.env]
commands:
  build:
    env: [secret]
    cmd: echo built
  tools:
    imports: [tools.ahoy.yml]
EOF2
  cat > "$BATS_TEST_TMPDIR/tools.ahoy.yml" <<'EOF2'
ahoyapi: v2
env: [secret]
commands:
  lint:
    cmd: echo linted
EOF2
  for args in "" "help" "help build" "tools" "config validate" "__complete b"; do
    run ./ahoy -f "$config" $args
    [[ "$output" != *"SECRET-KEY-MATERIAL"* ]]
    [[ "$output" != *"of env file"* ]]
    [[ "$output" != *"not found, continuing"* ]]
  done
}

@test "A malformed env file line is reported by number, not content" {
  printf 'GOOD=1\nSECRET-KEY-MATERIAL\n' > "$BATS_TEST_TMPDIR/secret"
  cat > "$config" <<'EOF2'
ahoyapi: v2
env: [secret]
commands:
  build:
    cmd: echo "GOOD=[$GOOD]"
EOF2
  run ./ahoy -f "$config" build
  [ "$status" -eq 0 ]
  [[ "$output" != *"SECRET-KEY-MATERIAL"* ]]
  [[ "$output" == *"ignoring line 2 of env file"*"expected KEY=VALUE"* ]]
  [[ "$output" == *"GOOD=[1]"* ]]
}

@test "An imported command named help still runs under its group" {
  cat > "$config" <<'EOF2'
ahoyapi: v2
commands:
  my:
    usage: Custom commands for this project. See `ahoy my help`.
    imports: [custom.ahoy.yml]
EOF2
  cat > "$BATS_TEST_TMPDIR/custom.ahoy.yml" <<'EOF2'
ahoyapi: v2
commands:
  help:
    cmd: echo "Custom Ahoy commands"
EOF2
  run ./ahoy -f "$config" my help
  [ "$status" -eq 0 ]
  [ "$output" = "Custom Ahoy commands" ]
}

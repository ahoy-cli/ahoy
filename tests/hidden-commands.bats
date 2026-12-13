#!/usr/bin/env bats

# Projects hide helpers such as `confirm` and call them from other commands.

setup() {
  config="$BATS_TEST_TMPDIR/.ahoy.yml"
  cat > "$config" <<'EOF2'
ahoyapi: v2
commands:
  build:
    usage: Build the project
    cmd: echo built
  confirm:
    usage: Ask before doing something
    cmd: echo "confirmed $1"
    hide: true
EOF2
}

@test "A hidden command is left out of the command list" {
  run ./ahoy -f "$config"
  [[ "$output" == *"build"* ]]
  [[ "$output" != *"confirm"* ]]

  run ./ahoy -f "$config" help
  [[ "$output" == *"build"* ]]
  [[ "$output" != *"confirm"* ]]
}

@test "A hidden command still runs when called by name" {
  run ./ahoy -f "$config" confirm "Proceed?"
  [ "$status" -eq 0 ]
  [ "$output" = "confirmed Proceed?" ]
}

#!/usr/bin/env bats

# Projects run Ahoy from anywhere inside them, such as `ahoy drush` from deep
# in web/, and their commands expect to run in the project root.

setup() {
  ahoy_bin="$PWD/ahoy"
  project="$BATS_TEST_TMPDIR/project"
  mkdir -p "$project/web/modules/custom" "$project/tools"
  cat > "$project/.ahoy.yml" <<'EOF2'
ahoyapi: v2
commands:
  where:
    cmd: pwd -P
  tools:
    imports: [tools/tools.ahoy.yml]
EOF2
  cat > "$project/tools/tools.ahoy.yml" <<'EOF2'
ahoyapi: v2
commands:
  lint:
    cmd: echo linted
EOF2
}

@test "A command run from a subdirectory runs in the project root" {
  cd "$project/web/modules/custom"
  run "$ahoy_bin" where
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$project" && pwd -P)" ]
}

@test "Imports resolve from the project root when run from a subdirectory" {
  cd "$project/web/modules/custom"
  run "$ahoy_bin" tools lint
  [ "$status" -eq 0 ]
  [ "$output" = "linted" ]
}

@test "A command dir is relative to the project root, not the invocation directory" {
  cat >> "$project/.ahoy.yml" <<'YML'
  frontend:
    dir: web/modules
    cmd: pwd -P
YML
  cd "$project/web/modules/custom"
  run "$ahoy_bin" frontend
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$project/web/modules" && pwd -P)" ]
}

@test "A command dir can be absolute" {
  cat >> "$project/.ahoy.yml" <<YML
  absolute:
    dir: "$project/web"
    cmd: pwd -P
YML
  cd "$project"
  run "$ahoy_bin" absolute
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$project/web" && pwd -P)" ]
}

@test "An empty command dir preserves project-root execution" {
  cat >> "$project/.ahoy.yml" <<'YML'
  empty:
    dir: ""
    cmd: pwd -P
YML
  cd "$project/web/modules/custom"
  run "$ahoy_bin" empty
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$project" && pwd -P)" ]
}

@test "Imported commands resolve dir relative to the project root" {
  cat >> "$project/tools/tools.ahoy.yml" <<'YML'
  where:
    dir: web
    cmd: pwd -P
YML
  cd "$project/web/modules/custom"
  run "$ahoy_bin" tools where
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$project/web" && pwd -P)" ]
}

@test "Command env files still resolve relative to the project root" {
  echo 'WORKDIR_MARKER=loaded' > "$project/vars.env"
  cat >> "$project/.ahoy.yml" <<'YML'
  frontend:
    dir: web
    env: vars.env
    cmd: printf '%s:%s\n' "$WORKDIR_MARKER" "$(pwd -P)"
YML
  cd "$project"
  run "$ahoy_bin" frontend
  [ "$status" -eq 0 ]
  [ "$output" = "loaded:$(cd "$project/web" && pwd -P)" ]
}

@test "A missing command dir fails without executing the command" {
  cat >> "$project/.ahoy.yml" <<'YML'
  missing:
    dir: absent
    cmd: echo executed
YML
  cd "$project"
  run "$ahoy_bin" missing
  [ "$status" -ne 0 ]
  [[ "$output" != *executed* ]]
}

@test "Command dir supports home-relative paths containing spaces" {
  export HOME="$BATS_TEST_TMPDIR/fake-home"
  mkdir -p "$HOME/my project"
  cat >> "$project/.ahoy.yml" <<'YML'
  home-dir:
    dir: "~/my project"
    cmd: pwd -P
YML
  cd "$project"
  run "$ahoy_bin" home-dir
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$HOME/my project" && pwd -P)" ]
}

@test "Explicit relative config paths determine the command dir base" {
  cat >> "$project/.ahoy.yml" <<'YML'
  frontend:
    dir: web/modules
    cmd: pwd -P
YML
  cd "$BATS_TEST_TMPDIR"
  run "$ahoy_bin" -f project/.ahoy.yml frontend
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$project/web/modules" && pwd -P)" ]
}

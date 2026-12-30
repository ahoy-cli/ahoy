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
  [[ "$output" == *"[error] Command 'missing' could not be started in '"*"absent'"* ]]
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

@test "A relative entrypoint is found from the project root when dir is set" {
  mkdir -p "$project/scripts"
  printf '#!/usr/bin/env bash\necho "wrapper in $(pwd -P)"\n' > "$project/scripts/run.sh"
  chmod +x "$project/scripts/run.sh"
  cat > "$project/.ahoy.yml" <<'YML'
ahoyapi: v2
entrypoint: [./scripts/run.sh, "{{cmd}}"]
commands:
  build:
    dir: web
    cmd: unused
YML
  expected="wrapper in $(cd "$project/web" && pwd -P)"

  cd "$project/web/modules"
  run "$ahoy_bin" build
  [ "$status" -eq 0 ]
  [ "$output" = "$expected" ]

  # A relative -f path makes the project root itself relative.
  cd "$BATS_TEST_TMPDIR"
  run "$ahoy_bin" -f project/.ahoy.yml build
  [ "$status" -eq 0 ]
  [ "$output" = "$expected" ]
}

@test "A command used as the entrypoint is found from its dir" {
  printf '#!/usr/bin/env bash\necho "local build"\n' > "$project/web/build.sh"
  chmod +x "$project/web/build.sh"
  cat > "$project/.ahoy.yml" <<'YML'
ahoyapi: v2
entrypoint: ["{{cmd}}"]
commands:
  build:
    dir: web
    cmd: ./build.sh
YML
  cd "$project"
  run "$ahoy_bin" build
  [ "$status" -eq 0 ]
  [ "$output" = "local build" ]
}

@test "A command that can't be started says why" {
  cat > "$project/.ahoy.yml" <<'YML'
ahoyapi: v2
entrypoint: [ahoy-no-such-binary, "{{cmd}}"]
commands:
  build:
    cmd: unused
YML
  cd "$project"
  run "$ahoy_bin" build
  [ "$status" -eq 1 ]
  [[ "$output" == *"[error] Command 'build' could not be started"*"ahoy-no-such-binary"* ]]
}

@test "A command that fails adds no error of Ahoy's own" {
  cat >> "$project/.ahoy.yml" <<'YML'
  fail:
    dir: web
    cmd: exit 3
YML
  cd "$project"
  run "$ahoy_bin" fail
  [ "$status" -eq 1 ]
  [[ "$output" != *"[error]"* ]]
}

@test "AHOY_CWD is the path from the project root to where Ahoy was called" {
  cat >> "$project/.ahoy.yml" <<'YML'
  cwd:
    cmd: echo "$AHOY_CWD"
  cwd-with-dir:
    dir: tools
    cmd: echo "$AHOY_CWD"
  here:
    cmd: cd "$AHOY_CWD" && pwd -P
YML
  cat >> "$project/tools/tools.ahoy.yml" <<'YML'
  cwd:
    cmd: echo "$AHOY_CWD"
YML
  cd "$project"
  run "$ahoy_bin" cwd
  [ "$output" = "." ]

  mkdir -p "$project/web/my theme"
  cd "$project/web/my theme"
  run "$ahoy_bin" cwd
  [ "$output" = "web/my theme" ]
  run "$ahoy_bin" cwd-with-dir
  [ "$output" = "web/my theme" ]
  run "$ahoy_bin" tools cwd
  [ "$output" = "web/my theme" ]
  run "$ahoy_bin" here
  [ "$output" = "$(pwd -P)" ]
}

@test "AHOY_CWD works when Ahoy is called from outside the project" {
  cat >> "$project/.ahoy.yml" <<'YML'
  cwd:
    cmd: echo "$AHOY_CWD"
  here:
    cmd: cd "$AHOY_CWD" && pwd -P
YML
  mkdir -p "$BATS_TEST_TMPDIR/elsewhere/deep"
  cd "$BATS_TEST_TMPDIR/elsewhere"
  run "$ahoy_bin" -f ../project/.ahoy.yml cwd
  [ "$output" = "../elsewhere" ]

  # Through a symlink, '..' would climb from the wrong directory.
  ln -s "$BATS_TEST_TMPDIR/elsewhere/deep" "$BATS_TEST_TMPDIR/link"
  cd "$BATS_TEST_TMPDIR/link"
  run "$ahoy_bin" -f "$project/.ahoy.yml" here
  [ "$status" -eq 0 ]
  [ "$output" = "$(pwd -P)" ]
}

@test "AHOY_CWD follows a symlinked directory inside the project" {
  cat >> "$project/.ahoy.yml" <<'YML'
  cwd:
    cmd: echo "$AHOY_CWD"
YML
  mkdir -p "$BATS_TEST_TMPDIR/shared-theme"
  ln -s "$BATS_TEST_TMPDIR/shared-theme" "$project/web/theme"
  cd "$project/web/theme"
  run "$ahoy_bin" cwd
  [ "$status" -eq 0 ]
  [ "$output" = "web/theme" ]
}

@test "AHOY_CWD replaces an inherited value and one from an env file" {
  echo 'AHOY_CWD=from-file' > "$project/vars.env"
  cat >> "$project/.ahoy.yml" <<'YML'
  cwd:
    env: vars.env
    cmd: echo "$AHOY_CWD"
YML
  cd "$project/web"
  AHOY_CWD=inherited run "$ahoy_bin" cwd
  [ "$status" -eq 0 ]
  [ "$output" = "web" ]
}

@test "config validate warns about a dir that is missing or has no effect" {
  cat > "$project/.ahoy.yml" <<'YML'
ahoyapi: v2
commands:
  missing:
    dir: absent
    cmd: pwd
  tools:
    dir: web
    imports: [tools/tools.ahoy.yml]
YML
  cd "$project"
  run "$ahoy_bin" config validate
  [ "$status" -eq 0 ]
  [[ "$output" == *"Directory 'absent' for command 'missing' can't be used"* ]]
  [[ "$output" == *"Command 'tools' sets 'dir' but has no 'cmd'"* ]]
}

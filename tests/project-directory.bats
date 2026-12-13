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

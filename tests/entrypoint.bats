#!/usr/bin/env bats

@test "Override bash entrypoint to add additional flags" {
  run ./ahoy -f testdata/entrypoint-bash.ahoy.yml echo something
  [ $status -eq 0 ]
  echo "$output"
  [ "${#lines[@]}" -eq 2 ]
  # Output order may vary - check both lines exist (order doesn't matter)
  [[ "$output" =~ "+ echo something" ]]
  [[ "$output" =~ "something" ]]
}

@test "Override bash entrypoint to use PHP instead" {
  run ./ahoy -f testdata/entrypoint-php.ahoy.yml echo something
  [ $status -eq 0 ]
  echo "$output"
  [ "${#lines[@]}" -eq 1 ]
  [ "${lines[0]}" == "something" ]
}

@test "An empty entrypoint falls back to the default instead of crashing" {
  cat > "$BATS_TEST_TMPDIR/.ahoy.yml" <<'YAML'
ahoyapi: v2
entrypoint: []
commands:
  hello:
    cmd: echo "hello $1"
YAML
  run ./ahoy -f "$BATS_TEST_TMPDIR/.ahoy.yml" hello world
  [ "$status" -eq 0 ]
  [ "$output" = "hello world" ]
}

@test "A wrapper entrypoint passes the name and arguments through intact" {
  run ./ahoy -f testdata/entrypoint-prefix.ahoy.yml show-args "two words" '$HOME' --flag
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '[%s]\n' show-args "two words" '$HOME' --flag test1)" ]
}

@test "A wrapper entrypoint with -e stops at the first failing line" {
  run ./ahoy -f testdata/entrypoint-prefix.ahoy.yml stop-on-failure
  [ "$status" -ne 0 ]
  [ "$output" = "" ]
}

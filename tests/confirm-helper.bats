#!/usr/bin/env bats

# The confirm helper in the example configs guards destructive commands, so a
# pre-set answer must be checked as strictly as a typed one.

setup() {
  export ORIGINAL_DIR=$(pwd)
  unset AHOY_CONFIRM_RESPONSE AHOY_CONFIRM_WAIT_SKIP
}

confirm_in() {
  "$ORIGINAL_DIR/ahoy" -f "$ORIGINAL_DIR/$1" confirm "Continue?"
}

for_each_config() {
  for config in examples/examples.ahoy.yml v2/examples/examples.ahoy.yml tests/.ahoy.yml; do
    "$@" "$config"
  done
}

expect_yes() {
  run confirm_in "$1"
  [ "$status" -eq 0 ] || { echo "$1: expected yes, got status $status: $output"; return 1; }
}

expect_no() {
  run confirm_in "$1"
  [ "$status" -eq 1 ] || { echo "$1: expected no, got status $status: $output"; return 1; }
  [[ "$output" =~ "cancelled" ]]
}

@test "confirm accepts y, yes and true as a pre-set answer" {
  export AHOY_CONFIRM_WAIT_SKIP=1
  for answer in y Y yes YES true; do
    export AHOY_CONFIRM_RESPONSE=$answer
    for_each_config expect_yes
  done
}

@test "confirm rejects any other pre-set answer" {
  export AHOY_CONFIRM_WAIT_SKIP=1
  for answer in n no N false maybe; do
    export AHOY_CONFIRM_RESPONSE=$answer
    for_each_config expect_no
  done
}

@test "confirm rejects a pre-set no without waiting" {
  export AHOY_CONFIRM_RESPONSE=n
  start=$(date +%s)
  for_each_config expect_no
  [ $(( $(date +%s) - start )) -lt 3 ]
}

@test "confirm reads a typed answer when none is pre-set" {
  confirm_typed() { printf '%s\n' "$1" | confirm_in "$2"; }
  for config in examples/examples.ahoy.yml v2/examples/examples.ahoy.yml tests/.ahoy.yml; do
    run confirm_typed y "$config"
    [ "$status" -eq 0 ]
    run confirm_typed n "$config"
    [ "$status" -eq 1 ]
    run confirm_typed "" "$config"
    [ "$status" -eq 1 ]
  done
}

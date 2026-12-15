#!/usr/bin/env bash
set -- __MISE_TASKS_BASH "$@"; eval "shift; \${$1-false} || ! $1=true" && return # shpp:source_guard

pushd "${BASH_SOURCE[0]%[/\\]*}" &>/dev/null || pushd . >/dev/null
. ./.lib/utils.sh
  init_temp_dir
popd >/dev/null || exit

# [TestName...] Run the Go tests with the given names, or all of them if none are given.
task_test() {
  local tests=
  local delim=
  local arg
  for arg in "$@"
  do
    tests="$tests$delim$arg"
    delim="|"
  done
  go test -v ${tests:+-run} ${tests:+"^($tests)$"} ./...
}

# Run the application with debug information.
task_run() {
  local name="${PROJECT_DIR##*/}"
  local package=./cmd/"$name"/
  local a_out="$TEMP_DIR/a.out$EXE_EXT"
  go build -gcflags='all=-N -l' -tags=debug,nop -o "$a_out" "$package"
  "$a_out" "$@"
}

# Update documentation files.
task_doc() {
  mdpp --in-place --allow-remote \
    README.md \
    DEVELOPMENT.md \
    #nop
}

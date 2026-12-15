#!/usr/bin/env sh
# vim: set filetype=sh tabstop=2 shiftwidth=2 expandtab :
# shellcheck shell=sh
set -- __LIB_APP_ENV_SH "$@"; eval "shift; \${$1-false} || ! $1=true" && return # shpp:source_guard

# Application environment ($APP_ENV) for scripts, such as task runners' tasks.
#
# The project can override these with environment variables, for example in its mise configuration. The defaults are below.
#   CSV_AVAILABLE_APP_ENVS: comma-separated list of valid values
#   DEFAULT_APP_ENV: value used when nothing else specifies one. It must be in $CSV_AVAILABLE_APP_ENVS.
#   CSV_CRITICAL_APP_ENVS: comma-separated list of values that need confirmation before critical operations
#
# $APP_ENV is set in each process that sources this file. With mise, do not set it in `[env]` of the configuration: values there are evaluated every time mise loads its configuration, so they cannot ask the user or fail safely.

: "${CSV_AVAILABLE_APP_ENVS:=development,staging,production}"
: "${DEFAULT_APP_ENV:=development}"
: "${CSV_CRITICAL_APP_ENVS:=staging,production}"
# Empty until `init_env` sets it. A value given from outside, such as `APP_ENV=test ./some-script`, is kept.
: "${APP_ENV:=}"

# Names of functions that `init_env` calls after it sets $APP_ENV, to set the variables that depend on it. Add one with `add_app_env_hook`.
app_env_hooks_4a1c2e9=

# Register a function that `init_env` calls after it sets $APP_ENV. If $APP_ENV is already set, call the function at once.
# Usage: add_app_env_hook function_name
add_app_env_hook() {
  app_env_hooks_4a1c2e9="$app_env_hooks_4a1c2e9 $1"
  if test -n "${APP_ENV-}"
  then
    "$1"
  fi
}

# Print the value that the user chooses from $CSV_AVAILABLE_APP_ENVS. Use gum(1) if it is on $PATH, or else prompt on stderr and read the answer from stdin, which must be a terminal.
choose_app_env() {
  # Split the comma-separated list into words.
  local IFS=,
  if command -v gum >/dev/null 2>&1
  then
    # shellcheck disable=SC2086
    gum choose --selected "$DEFAULT_APP_ENV" $CSV_AVAILABLE_APP_ENVS
    return
  fi
  if ! test -t 0
  then
    echo "Cannot ask for \$APP_ENV: stdin is not a terminal." >&2
    return 1
  fi
  local i=0 env answer
  for env in $CSV_AVAILABLE_APP_ENVS
  do
    i=$((i + 1))
    echo "$i) $env" >&2
  done
  while :
  do
    printf "Choose an environment by number or name [%s]: " "$DEFAULT_APP_ENV" >&2
    read -r answer || return 1
    test -z "$answer" && answer="$DEFAULT_APP_ENV"
    i=0
    for env in $CSV_AVAILABLE_APP_ENVS
    do
      i=$((i + 1))
      if test "$answer" = "$i" || test "$answer" = "$env"
      then
        echo "$env"
        return 0
      fi
    done
    echo "Invalid choice: $answer" >&2
  done
}

# Set $APP_ENV in the current process, and call the registered hooks.
# Usage: init_env [app_env]
# Without an argument, the value is taken from $APP_ENV, then from the first profile in $MISE_ENV if mise sets it, then from $DEFAULT_APP_ENV. If the value is "ask", the user chooses one.
init_env() {
  local app_env
  if test $# -gt 0
  then
    app_env="$1"
  elif test -n "${APP_ENV-}"
  then
    app_env="$APP_ENV"
  elif test -n "${MISE_ENV-}"
  then
    app_env="${MISE_ENV%%,*}"
  else
    app_env="$DEFAULT_APP_ENV"
  fi
  if test "$app_env" = ask
  then
    app_env="$(choose_app_env)" || exit 1
  fi
  case ",$CSV_AVAILABLE_APP_ENVS," in
    (*",$app_env,"*)
      ;;
    (*)
      echo "\$APP_ENV must be one of \"$CSV_AVAILABLE_APP_ENVS\". Got: \"$app_env\"." >&2
      exit 1
      ;;
  esac
  APP_ENV="$app_env"
  export APP_ENV
  local hook
  for hook in $app_env_hooks_4a1c2e9
  do
    "$hook"
  done
}

# Ask the user to confirm an operation if $APP_ENV is one of $CSV_CRITICAL_APP_ENVS, and exit if the user declines. Use gum(1) if it is on $PATH, or else prompt on stderr and read the answer from stdin, which must be a terminal.
confirm_critical() {
  case ",$CSV_CRITICAL_APP_ENVS," in
    (*",$APP_ENV,"*)
      ;;
    (*)
      return 0
      ;;
  esac
  local message="You are performing a critical operation on the \"$APP_ENV\" environment. Proceed?"
  if command -v gum >/dev/null 2>&1
  then
    gum confirm --default=no "$message" && return 0
    exit 1
  fi
  if ! test -t 0
  then
    echo "Cannot confirm the critical operation on the \"$APP_ENV\" environment: stdin is not a terminal." >&2
    exit 1
  fi
  local answer
  printf "%s [y/N]: " "$message" >&2
  read -r answer || exit 1
  case "$answer" in
    (y|Y|yes|Yes|YES)
      return 0
      ;;
  esac
  exit 1
}

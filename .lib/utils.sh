#!/usr/bin/env sh
# vim: set filetype=sh tabstop=2 shiftwidth=2 expandtab :
# shellcheck shell=sh
# shellcheck disable=SC2034 # ShellCheck: SC2034 – foo appears unused. Verify it or export it. https://www.shellcheck.net/wiki/SC2034
set -- __LIB_UTILS_SH "$@"; eval "shift; \${$1-false} || ! $1=true" && return # shpp:source_guard

# ==========================================================================
#region Global variables.

# The initial working directory when the command was started.
: "${INITIAL_DIR:=${MISE_ORIGINAL_CWD-}}" # https://mise.jdx.dev/tasks/toml-tasks.html
: "${INITIAL_DIR:=${INIT_CWD-}}" # https://docs.npmjs.com/cli/v8/using-npm/scripts
test -z "$INITIAL_DIR" && unset INITIAL_DIR

# Current project directory.
: "${PROJECT_DIR:=${MISE_PROJECT_ROOT-}}"
test -z "$PROJECT_DIR" && unset PROJECT_DIR

# The project directory where the task is defined.
: "${TASK_PROJECT_DIR:=${MISE_CONFIG_ROOT-}}"
: "${TASK_PROJECT_DIR:=${_APPDIR-}}"
test -z "$TASK_PROJECT_DIR" && unset TASK_PROJECT_DIR

# Verbosity.
: "${VERBOSE-}"

#endregion

# ==========================================================================
#region Platform detection. Detect platform without using subprocesses whenever possible, since subprocess creation is expensive and these functions are called frequently.

# Windows
is_windows() {
  test -d \\
}

# MSYS2 on Windows
is_msys2() {
  test -d \\ -a -d /proc
}

# BusyBox for Windows Ash
is_bbwin() {
  test -d \\ -a ! -d /proc -a "${BB_GLOBBING+set}"
}

is_macos() {
  test -f /System/Library/CoreServices/SystemVersion.plist
}

is_bsd() {
  is_macos || test -r /etc/rc.subr
}

is_mise() {
  # Executed under Mise, even if not in an activated shell environment
  test "${__MISE_DIFF-}" && return 0
  # Running in a Mise task
  test "${MISE_CONFIG_ROOT-}" && return 0
  # Otherwise
  return 1
}

is_linux() {
  local line
  # Some Linux environments in Docker containers lack /sys/kernel, so this check is not used.
  # test -d /proc -a -d /sys/kernel
  # MSYS2 (Cygwin) also has /proc, but its /proc/version starts with "MSYS_NT-" or "CYGWIN_NT-", not "Linux version".
  read -r line 2>/dev/null </proc/version || return 1
  case "$line" in
    ("Linux version "*) ;;
    (*) return 1;;
  esac
  return 0
  # Strict check
  # test -r /proc/sys/kernel/ostype \
  #   && read -r REPLY </proc/sys/kernel/ostype \
  #   && test "$REPLY" = Linux
}

is_debian() {
  test -f /etc/debian_version
}

is_alpine() {
  test -f /etc/alpine-release
}

is_bash_bin() {
  if test $# -eq 0
  then
    test "${BASH_VERSION+set}"
  else
    # shellcheck disable=SC3028
    # shellcheck disable=SC3054
    is_bash_bin && test "${BASH_VERSINFO[0]}" -ge "$1"
  fi
}

is_bash_posix() {
  # shellcheck disable=SC3010
  # shellcheck disable=SC3028
  is_bash_bin "$@" && [[ ":$SHELLOPTS:" = *:posix:* ]]
}

is_bash_native() {
  # shellcheck disable=SC3010
  # shellcheck disable=SC3028
  is_bash_bin "$@" && [[ ":$SHELLOPTS:" != *:posix:* ]]
}

is_brush() {
  test "${BRUSH_VERSION+set}"
}

# Executable file extension.
EXE_EXT=
if is_windows
then
  EXE_EXT=.exe
fi
readonly EXE_EXT

#endregion

# ==========================================================================
#region Basic utilities.

readonly CH_LF="
"
readonly CH_TAB="	"
readonly CH_ESC=""
readonly CH_SPC=" "

# Unit separator (US), Information Separator 1
readonly CH_US=""
readonly CH_IS1="$CH_US"
# Record separator (RS), Information Separator 2
readonly CH_RS=""
readonly CH_IS2="$CH_RS"
# Group separator (GS), Information Separator 3
readonly CH_GS=""
readonly CH_IS3="$CH_GS"
# File separator (FS), Information Separator 4
readonly CH_FS=""
readonly CH_IS4="$CH_FS"

readonly SIGHUP=1
readonly SIGINT=2
readonly SIGPIPE=13
readonly SIGALRM=14
readonly SIGTERM=15

: "${SIGUSR1-}"
: "${SIGUSR2-}"
if is_msys2 || is_macos
then
  SIGUSR1=30
  SIGUSR2=31
elif is_linux
then
  SIGUSR1=10
  SIGUSR2=12
fi
if test -n "${SIGUSR1-}"
then
  readonly SIGUSR1
  readonly SIGUSR2
fi

readonly RC_SIGHUP=$((128 + SIGHUP))
readonly RC_SIGINT=$((128 + SIGINT))
readonly RC_SIGPIPE=$((128 + SIGPIPE))
readonly RC_SIGALRM=$((128 + SIGALRM))
readonly RC_SIGTERM=$((128 + SIGTERM))

: "${RC_SIGUSR1-}"
: "${RC_SIGUSR2-}"
if test -n "${SIGUSR1-}"
then
  readonly RC_SIGUSR1=$((128 + SIGUSR1))
  readonly RC_SIGUSR2=$((128 + SIGUSR2))
fi

foo_404b37f() {
  :
}

# The EXIT handler runs when the script runs to the end, or when the `exit`
# builtin is called. In Bash, it also runs on receiving a terminating signal.
# shellcheck disable=SC2064
trap_terminating_signals() {
  trap "exit $RC_SIGHUP" HUP
  trap "exit $RC_SIGINT" INT
  trap "exit $RC_SIGPIPE" PIPE
  trap "exit $RC_SIGALRM" ALRM
  trap "exit $RC_SIGTERM" TERM
  local signal
  for signal in "$@"
  do
    trap exit "$signal"
  done
}

usv_called_25b9fbb=

# Guard against multiple calls. $1 is a unique ID. Calls from a different directory are regarded as different calls.
first_call() {
  case "$CH_US$usv_called_25b9fbb" in
    (*"$CH_US$PWD|$1$CH_US"*)
      return 1
      ;;
  esac
  usv_called_25b9fbb="$PWD|$1$CH_US$usv_called_25b9fbb"
}

# Check if stdio is tty.
is_terminal() {
  test -t 0 -a -t 1
}

usv_called_6b2a1df=

# Run only once. Calls from a different directory are regarded as different calls.
run_once() {
  case "$CH_US$usv_called_6b2a1df" in
    (*"$CH_US$PWD|$*$CH_US"*)
      return 0
      ;;
  esac
  usv_called_6b2a1df="$usv_called_6b2a1df$PWD|$*$CH_US"
  "$@"
}

# File descriptor numbers used in the library, allocated in descending order from 9 so that they do not overlap with each other or with those in user scripts, which are expected to use ascending numbers from 3. Keep them at 9 or lower, since POSIX requires shells to support only 0 to 9, and multi-digit numbers do not work on Dash. A number on the left of a redirection operator cannot be a parameter expansion, so such a redirection needs `eval`.
readonly FD_FLOCK=9
readonly FD_MEMOIZE_STDOUT=8
readonly FD_WATCH_EVENTS=7

arg0_basename() {
  echo "${0##*[/\\]}"
}

#endregion

# ==========================================================================
#region Temporary directory and cleaning up

: "${TEMP_DIR-}"

# Traps are reset in subshells, so "${signal}_cmds" must be reset too.
# — Command Execution Environment (Bash Reference Manual) https://doc.guix.gnu.org/bash/latest/en/html_node/Command-Execution-Environment.html
# shellcheck disable=SC3028
reset_cmds_if_new_subshell_f2fb3bc() {
  local signal="$1"
  local cmds_var_name="${signal}_cmds_054cf7c"
  local bashpid_var_name="${signal}_prev_bashpid_73b382c"
  if eval test \$"$cmds_var_name" != :
  then
    # Note that `trap -p ...` of Bash >= 4 output inside a Bash subshell
    # reflects the parent shell's state, so it cannot be relied on for this
    # check.
    if eval "test -n \"\$$bashpid_var_name\"" # Bash >= 4
    then
      if eval test "\$$bashpid_var_name" != "$BASHPID"
      then
        eval "$cmds_var_name=:"
      fi
    else # The others
      # Piping directly into grep would check the subshell's own trap (since a
      # pipeline stage runs in a subshell), so write the parent shell's trap
      # state to a temp file first and grep that instead.
      local temp_file
      if test "${TEMP_DIR+set}"
      then
        temp_file="$TEMP_DIR"/16979dd
      else
        temp_file="$(mktemp)"
      fi
      trap >"$temp_file"
      if ! grep -E -e "[[:space:]]$signal\$" "$temp_file" >/dev/null 2>&1
      then
        eval "$cmds_var_name=:"
      fi
      rm -f "$temp_file"
    fi
  fi
  test "${BASHPID+set}" && eval "$bashpid_var_name=$BASHPID" || :
}

signal_valid_6fbb8c5() {
  local haystack=",EXIT,TERM,"
  local signal
  for signal in "$@"
  do
    case "$haystack" in
      (*,$signal,*) ;;
      (*) return 1;;
    esac
  done
}

add_signal_handler() {
  local signal_handler="$1"
  shift
  signal_valid_6fbb8c5 "$@" || return
  local signal
  for signal in "$@"
  do
    reset_cmds_if_new_subshell_f2fb3bc "$signal"
    local cmds_var_name="${signal}_cmds_054cf7c"
    local haystack=
    eval "haystack=\";\$$cmds_var_name;\""
    case "$haystack" in
      (*";${signal_handler};"*) return 0;;
    esac
    local cmds=
    eval "cmds=\"$signal_handler;\$$cmds_var_name\""
    eval "$cmds_var_name=\"$cmds\""
    # shellcheck disable=SC2064
    trap "$cmds" "$signal"
  done
}

remove_signal_handler_6b58050() {
  local signal_handler="$1"
  shift
  signal_valid_6fbb8c5 "$@" || return
  local signal
  for signal in "$@"
  do
    local cmds_var_name="${signal}_cmds_054cf7c"
    reset_cmds_if_new_subshell_f2fb3bc "$signal"
    local haystack=
    eval haystack="\";\$$cmds_var_name;\""
    local cmds
    cmds="$(echo "$haystack" | sed -e "s/;$signal_handler;//" -e 's/^;//' -e 's/;$//')"
    eval "$cmds_var_name=\"$cmds\""
    # shellcheck disable=SC2064
    trap "$cmds" "$signal"
  done
}

EXIT_cmds_054cf7c=:
EXIT_prev_bashpid_73b382c=

add_exit_handler() {
  add_signal_handler "$1" EXIT
}

remove_exit_handler() {
  remove_signal_handler_6b58050 "$1" EXIT
}

cleanup_temp_dir_a395082() {
  rm -fr "$TEMP_DIR"
  unset TEMP_DIR
}

# Create a temporary directory and assign $TEMP_DIR env var
init_temp_dir() {
  test "${TEMP_DIR+set}" && return 0
  TEMP_DIR="$(mktemp -d)"
  add_exit_handler cleanup_temp_dir_a395082
}

cleanup_child_processes() {
  "${VERBOSE-false}" && echo Cleaning up child processes >&2
  if is_bbwin
  then
    kill -TERM -$$ || return $?
    return
  fi
  kill -TERM 0
}

# Register the child-processes cleanup trap handler. Note that, as a result, a
# TERM signal is sent to the entire process group.
register_child_cleanup() {
  first_call 5f719a3 || return 0
  add_exit_handler cleanup_child_processes
  # Deliberately `trap : TERM` (a no-op command), not `trap "" TERM`: the
  # latter sets SIG_IGN, which — unlike a trap with an actual command — is
  # inherited by subshells and exec'd children, which we don't want here.
  trap : TERM
}

# Call the finalization function before `exec` which does not call trap function.
run_exit_handlers() {
  reset_cmds_if_new_subshell_f2fb3bc EXIT
  $EXIT_cmds_054cf7c
  EXIT_cmds_054cf7c=:
}

clean_exec() {
  run_exit_handlers
  exec "$@"
}

stop_process() {
  local pid="$1"
  if test -r /proc/"$pid"/winpid
  then
    local winpid
    winpid=$(cat /proc/"$pid"/winpid)
    taskkill //F //T //PID "$winpid" >/dev/null 2>&1 || :
  else
    kill "$pid" >/dev/null 2>&1 || :
  fi
}

# SIGTERM handler stack.

TERM_cmds_054cf7c=:
TERM_prev_bashpid_73b382c=

add_term_handler() {
  add_signal_handler "$1" TERM
}

remove_term_handler() {
  remove_signal_handler_6b58050 "$1" TERM
}

#endregion

# ==========================================================================
#region Directory stack.

psv_dirs_4c15d80=""

# `pushd` alternative.
push_dir() {
  local pwd="$PWD"
  if ! cd "$1" 2>/dev/null
  then
    echo "Directory does not exist: $1" >&2
    return 1
  fi
  psv_dirs_4c15d80="$pwd|$psv_dirs_4c15d80"
}

# `popd` alternative.
pop_dir() {
  if test -z "$psv_dirs_4c15d80"
  then
    echo "Directory stack is empty" >&2
    return 1
  fi
  local dir="${psv_dirs_4c15d80%%|*}"
  psv_dirs_4c15d80="${psv_dirs_4c15d80#*|}"
  cd "$dir" || return 1
}

#endregion

# ==========================================================================
#region Misc utilities.

# Print call stack if available.
print_call_stack() {
  if test $# -gt 0
  then
    # shellcheck disable=SC2059
    echo "$@" >&2
  fi
  if is_bash_bin
  then
    local frame
    local i=0
    # shellcheck disable=SC3044
    while frame="$(caller $i)"
    do
      # shellcheck disable=SC2086
      set -- $frame
      local line="$1"
      local sub="$2"
      local file="$3"
      printf "  at %s (%s:%s)\n" "$sub" "$(realpath -q "$file" || echo "$file")" "$line" >&2
      # shellcheck disable=SC3006,SC3018
      ((++i))
    done
  else
    echo "  at $0" >&2
  fi
  :
}

# Check if external command exists in $PATH.
has_external_command() {
  # test -x "$(command -v "$1" 2>/dev/null)"
  # command which "$1" >/dev/null # `command` does not ignore builtins
  # env which "$1" >/dev/null
  which "$1" >/dev/null 2>&1
}

# Assign stdin input stream to variable, preserving whether the input ends with
# a trailing newline.
assign_stdin() {
  local var_name="$1"
  if is_bash_bin
  then
    eval "IFS='' read -r -d '' \"$var_name\"" || :
    return
  fi
  eval "$var_name="
  local REPLY
  while :
  do
    if ! IFS='' read -r REPLY
    then
      test -n "$REPLY" && eval "$var_name=\"\$$var_name\$REPLY\""
      break
    fi
    eval "$var_name=\"\$$var_name\$REPLY\$CH_LF\""
  done
}

# Assign the output of printf to the variable whose name is given, as `printf -v` of Bash does. Other shells write the output to a temporary file and read it back, rather than using a command substitution, which would strip the trailing newlines. The local variable has a hash-suffixed name, so that it does not shadow the variable whose name is given.
# Usage: printf_v var_name format [args...]
printf_v() {
  local var_name_126cf04="$1"
  shift
  if is_bash_bin
  then
    # shellcheck disable=SC2059
    # shellcheck disable=SC3045
    printf -v "$var_name_126cf04" "$@"
  else
    local file_path
    file_path="$(mktemp)"
    # shellcheck disable=SC2059
    printf "$@" >"$file_path"
    eval "$var_name_126cf04="
    assign_stdin "$var_name_126cf04" <"$file_path"
    rm -f "$file_path"
  fi
}

# Assign the value to the variable whose name is given, or print it if the name is empty.
# Usage: print_to var_name value
print_to() {
  if test -n "$1"
  then
    eval "$1=\$2"
  else
    printf '%s\n' "$2"
  fi
}

# Canonicalize path
canon_path() {
  local target="$1"
  is_msys2 && target="$(cygpath -u "$target")"
  realpath "$target"
}

# Check if root directory
is_root_dir() {
  local dir="$1"
  dir="$(canon_path "$dir")"
  local parent_dir
  parent_dir="$(dirname "$dir")"
  test "$dir" = "$parent_dir"
}

# `grep -q` that reads all the input. `grep -q` exits on the first match, which makes the preceding command in a pipeline fail with SIGPIPE, and the pipeline fail under `pipefail`.
grep_quiet() {
  grep "$@" >/dev/null
}

# Prepend a directory to $PATH unless it is already included.
prepend_path() {
  while test $# -gt 0
  do
    case ":$PATH:" in
      (*:"$1":*)
        ;;
      (*)
        PATH="$1:$PATH"
        ;;
    esac
    shift
  done
}

# The file descriptor of the lock held by this shell, or empty if none.
flock_fd_dcfe4c8=

# Release the lock taken by `try_flock` or `wait_flock`.
release_flock() {
  if test -z "$flock_fd_dcfe4c8"
  then
    echo "No lock is held." >&2
    return 1
  fi
  eval "exec $flock_fd_dcfe4c8<&-"
  flock_fd_dcfe4c8=
}

# Take an exclusive lock on the file $1, releasing the one this shell already holds. $2 is `LOCK_NB` not to block, or empty to block.
flock_d17fb3c() {
  local nb="$2"
  test -n "$flock_fd_dcfe4c8" && release_flock
  local lock_fd
  if is_bash_bin 4
  then
    eval 'exec {lock_fd}<"$1"'
  else
    lock_fd="$FD_FLOCK"
    eval "exec $lock_fd<\"\$1\""
  fi
  flock_fd_dcfe4c8="$lock_fd"
  local rc=0
  if has_external_command flock
  then
    flock ${nb:+-n} "$lock_fd"
  elif has_external_command perl
  then
    perl -mFcntl=:flock -e "open(LOCK,'<&=$lock_fd');exit(!flock(LOCK,LOCK_EX${nb:+|$nb}))"
  elif has_external_command python3
  then
    python3 -c "from fcntl import *;flock($lock_fd,LOCK_EX${nb:+|$nb})" 2>/dev/null
  elif has_external_command ruby
  then
    ruby -e "exit(File.open($lock_fd).flock(File::LOCK_EX${nb:+|File::$nb}))"
  elif has_external_command php
  then
    php -r "exit(flock(fopen('php://fd/$lock_fd','r'),LOCK_EX${nb:+|$nb})?0:1);"
  else
    echo "No command available to take a file lock." >&2
    exit 1
  fi || rc=$?
  test "$rc" -ne 0 && release_flock
  return "$rc"
}

# Try to take an exclusive lock on a file without blocking. Fails if another process holds the lock. A shell holds one lock at a time. The lock is held until `release_flock` is called, or until this shell exits, and also while a child process that inherited the file descriptor is running.
try_flock() {
  flock_d17fb3c "$1" LOCK_NB
}

# Take an exclusive lock on a file, blocking until it becomes available. See `try_flock` for how long the lock is held.
wait_flock() {
  flock_d17fb3c "$1" ""
}

if is_macos
then
  shuf() {
    sort -R "$@"
  }

  tac() {
    tail -r
  }
fi

# Left/Right-Word-Boundary regex is incompatible with BSD sed // re_format(7) https://man.freebsd.org/cgi/man.cgi?query=re_format&sektion=7
LWB='\<'
RWB='\>'
if is_bsd
then
  LWB='[[:<:]]'
  RWB='[[:>:]]'
fi
readonly LWB RWB

# Get the space-separated nth (1-based) field.
field() {
  # Print 1-indexed n-th field of input lines.
  awk "{ print \$${1}} "
}

# Expand one or more extended glob patterns (globstar `**`, brace `{a,b}`,
# ksh-style `!(...)`/`@(...)` etc.) into the matching file names, one per line.
# /bin/sh itself has no such support, so this shells out to an interpreter that
# does: zsh (`setopt extendedglob`) on macOS, or a modern bash (`shopt -s
# extglob globstar`) on Linux/MSYS2. Returns failure if neither interpreter is
# available.
extglob() {
  if is_macos # Zsh
  then
    zsh -c 'setopt extendedglob nullglob dotglob; printf "%s\n" $~*' "" "$@"
  elif is_msys2 || is_linux # Bash >= 4
  then
    bash -O extglob -O globstar -c 'shopt -s nullglob dotglob; IFS=; printf "%s\n" $*' "" "$@"
  else
    echo "No shell interpreter available that can expand extended glob patterns." >&2
    return 1
  fi
}

# Return success if the given FD number is currently open (any mode).
is_fd_open() {
  # `command` keeps a redirection error on the special builtin `:` from terminating the shell in POSIX-conforming shells.
  { command : >&"$1"; } 2>/dev/null
}

# Number of frames on the Bash function call stack, excluding the top-level
# `main`, that have been declared to be in tail position. A call is declared so
# either by `tail_call` (see below), which adds 2 for its own frame and its
# callee's, or by prefixing `TAIL_DEPTH=$((TAIL_DEPTH+1))` to a direct call.
# This also applies to the call of the entry function from the top level.
# `tail_exec` compares this number with `${#FUNCNAME[@]}` to detect whether every
# frame between the top level and `tail_exec` is in tail position.
: "${TAIL_DEPTH:=0}"

# Exec only if every caller on the function call stack has declared that this is
# a "tail" call. Otherwise simply call it.
tail_exec() {
  # `+2` accounts for excluding the top-level frame (`main`) and this function itself.
  if "${FORCE_EXEC-false}" || { test "${BASH_VERSION+set}" && eval 'test ${#FUNCNAME[@]} -eq $((TAIL_DEPTH + 2))'; }
  then
    set -- exec "$@"
    run_exit_handlers
  fi
  "$@"
}

# Call the given command in tail position, so that a `tail_exec` at the end of
# that command replaces the current process via exec(2) instead of forking.
# TAIL_DEPTH is increased by 2: one for this function's own call frame and one
# for the call frame of the target command. The target must be a shell function,
# since other commands do not push a frame and would also receive TAIL_DEPTH as
# an environment variable. Otherwise, a warning is printed and the command is
# simply called.
tail_call() {
  # shellcheck disable=SC3044
  if is_bash_bin && ! declare -F "$1" >/dev/null
  then
    echo "tail_call: Not a shell function: $1" >&2
    "$@"
    return
  fi
  TAIL_DEPTH=$((TAIL_DEPTH + 2)) "$@"
}

# Save the environment variable "$1" as it is, so that `restore_env` can bring it back after a hook changes it. Only the first call in a process tree saves it: SAVED_<name>_STATE, exported, records that it was saved and whether the variable was set, and SAVED_<name> its value. A child process, which sees the variable as a hook changed it, keeps what its ancestor saved.
# The state is kept apart from the value, as an unset or empty SAVED_<name> could not tell "not saved yet" from "saved, and unset or empty".
# Usage: save_env NAME
save_env() {
  case "$1" in
    (*[!A-Za-z0-9_]*|[0-9]*|'') echo "save_env: invalid variable name: $1" >&2; return 1;;
  esac
  eval "test \"\${SAVED_${1}_STATE+set}\"" && return 0
  if eval "test \"\${$1+set}\""
  then
    eval "SAVED_$1=\"\$$1\""
    eval "SAVED_${1}_STATE=set"
    export "SAVED_$1"
  else
    eval "SAVED_${1}_STATE=unset"
  fi
  export "SAVED_${1}_STATE"
}

# Bring the environment variable "$1" back to what `save_env` saved: export its value if it was set, or unset it if it was not. Do nothing if it was not saved.
# Usage: restore_env NAME
restore_env() {
  case "$1" in
    (*[!A-Za-z0-9_]*|[0-9]*|'') echo "restore_env: invalid variable name: $1" >&2; return 1;;
  esac
  local state_9d3b6e1
  eval "state_9d3b6e1=\"\${SAVED_${1}_STATE-}\""
  case "$state_9d3b6e1" in
    (set)
      eval "$1=\"\$SAVED_$1\""
      # shellcheck disable=SC2163 # Export the variable named by "$1".
      export "$1"
      ;;
    (unset) unset "$1";;
  esac
}

#endregion

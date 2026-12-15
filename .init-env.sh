#!/usr/bin/env sh
set -- __INIT_ENV_SH "$@"; eval "shift; \${$1-false} || ! $1=true" && return # shpp:source_guard

if test "${BASH_VERSION+set}"; then eval 'cd "${BASH_SOURCE%[/\\]*}"' || cd .; elif test "${1-}" = _SCRDIR; then cd "$2" || exit; else cd "${0%[/\\]*}" || cd .; fi 2>/dev/null; set -- _SCRDIR ./.lib "$OLDPWD" "$@" # shpp:sources
. ./.lib/app-env.sh
shift 2; set -- _SCRDIR . "$@" # shpp:sources_chdir
. ./.init-env-docker.sh
cd "$3" || exit; shift 3 # /shpp:sources

init_env

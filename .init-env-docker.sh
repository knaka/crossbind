#!/usr/bin/env sh
set -- __INIT_ENV_DOCKER_SH "$@"; eval "shift; \${$1-false} || ! $1=true" && return # shpp:source_guard

if test "${BASH_VERSION+set}"; then eval 'cd "${BASH_SOURCE%[/\\]*}"' || cd .; elif test "${1-}" = _SCRDIR; then cd "$2" || exit; else cd "${0%[/\\]*}" || cd .; fi 2>/dev/null; set -- _SCRDIR ./.lib "$OLDPWD" "$@" # shpp:sources
. ./.lib/utils.sh
. ./.lib/app-env.sh
cd "$3" || exit; shift 3 # /shpp:sources

# Print the Docker CLI's config directory: $DOCKER_CONFIG, or .docker in the user's home as docker(1) sees it, which on Windows is %USERPROFILE%, not the shell's $HOME (MSYS2's is /home/<user>). Backslashes are turned into slashes, so that the shell can use the path as it is.
docker_config_dir_6a1f3c2() {
  if test -n "${DOCKER_CONFIG-}"
  then
    printf "%s\n" "$DOCKER_CONFIG"
  elif is_windows
  then
    printf "%s\n" "$USERPROFILE/.docker"
  else
    printf "%s\n" "$HOME/.docker"
  fi | tr "\\\\" /
}

# Print the current Docker context from the Docker CLI's config file, without docker(1). Prints nothing if the file names none.
docker_current_context_6a1f3c2() {
  local config
  config="$(docker_config_dir_6a1f3c2)/config.json"
  test -r "$config" || return 0
  command -v jq >/dev/null 2>&1 || return 0
  jq -r '.currentContext // empty' <"$config"
}

# Print the Docker endpoint of the named context from the context's metadata file, without docker(1). Prints nothing for the "default" context or an unknown one.
docker_context_host_6a1f3c2() {
  command -v jq >/dev/null 2>&1 || return 0
  # A context's directory is named after the SHA-256 of its name; selecting by name from all the metadata files avoids hashing.
  cat "$(docker_config_dir_6a1f3c2)"/contexts/meta/*/meta.json 2>/dev/null \
  | jq -r --arg name "$1" 'select(.Name == $name) | .Endpoints.docker.Host // empty'
}

# DOCKER_BUILDKIT as it was before the hook below changed it.
save_env DOCKER_BUILDKIT

init_docker_ee1fa30() {
  local cmd_available=false
  command -v docker >/dev/null 2>&1 && cmd_available=true
  if ! test "${DOCKER_CONTEXT+set}"
  then
    if "$cmd_available"
    then
      DOCKER_CONTEXT="$(docker context show 2>/dev/null)"
    else
      DOCKER_CONTEXT="$(docker_current_context_6a1f3c2)"
    fi
    test -n "$DOCKER_CONTEXT" || DOCKER_CONTEXT=default
    export DOCKER_CONTEXT
  fi

  # Set DOCKER_HOST to the context's endpoint for the libraries and tools that read only DOCKER_HOST and ignore Docker contexts. Derive it every time, as one inherited from the parent would not follow a DOCKER_CONTEXT given on the command line, and docker(1) itself would prefer it to DOCKER_CONTEXT.
  local docker_host
  if "$cmd_available"
  then
    docker_host="$(docker context inspect "$DOCKER_CONTEXT" --format "{{.Endpoints.docker.Host}}" 2>/dev/null)"
  else
    docker_host="$(docker_context_host_6a1f3c2 "$DOCKER_CONTEXT")"
  fi
  if test -n "$docker_host"
  then
    DOCKER_HOST="$docker_host"
    export DOCKER_HOST
  fi

  case "${DOCKER_CONTEXT-}" in
    (dockless)
      # Use the classic builder, not BuildKit. As of dkl (dockless) 0.1.0, whose README lists BuildKit in its API as not yet supported, dkl has the classic builder only, and BuildKit run by buildx in a dkl container fails, as dkl does not implement the xattr system calls it uses. The variable is exported so that every docker(1) call that runs in this environment sees it.
      export DOCKER_BUILDKIT=0
      ;;
    (*)
      # The value set above for dkl, inherited from a parent run in a dkl context, would otherwise stay in effect for this other context.
      restore_env DOCKER_BUILDKIT
      ;;
  esac
}

add_app_env_hook init_docker_ee1fa30

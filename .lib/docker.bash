#!/usr/bin/env bash
set -- __LIB_DOCKER_BASH "$@"; eval "shift; \${$1-false} || ! $1=true" && return # shpp:source_guard

pushd "${BASH_SOURCE[0]%[/\\]*}" &>/dev/null || pushd . >/dev/null
. ./utils.sh
. ./datetime.sh
popd >/dev/null || exit

# Build the image from the Dockerfile and tag it with the name, only when the image is missing or older than the Dockerfile, as `docker build` of dkl takes long even when every step is cached. The build context is the current directory, but only the Dockerfile is compared: changes of the files that it copies from the context do not trigger a build. The build output goes to stderr so that it does not mix with the caller's output.
# Usage: docker_build_if_outdated <image> <dockerfile>
docker_build_if_outdated() {
  local image="$1"
  local dockerfile="$2"
  local created_at
  local mtime
  last_mod_epoch -v mtime "$dockerfile" || return
  # .Created is an ISO 8601 datetime in UTC.
  # Without a creation time of the image to compare, build it but leave the Dockerfile's modification time as it is.
  if ! created_at="$(docker image inspect --format '{{.Created}}' "$image" 2>/dev/null)" \
    || ! iso_to_epoch -v created_at "$created_at"
  then
    docker build --quiet --tag "$image" --file "$dockerfile" . >&2
    return
  fi
  if test "$created_at" -lt "$mtime"
  then
    docker build --quiet --tag "$image" --file "$dockerfile" . >&2 || return
    touch_epoch --mtime=$((created_at-1)) "$dockerfile"
  fi
}

# Run a command in a container, with a TTY if both stdin and stdout are terminals.
docker_run_auto_tty() {
  if is_terminal
  then
    set -- --tty "$@"
  fi
  docker run --interactive "$@"
}

# Run a command in a throwaway container of the image, building it first from the Dockerfile if given and outdated, with the current directory mounted at /work.
# Usage: run_docker_container --image=<image> [--tag=<tag>] [--dockerfile=<file>] [--env=<name>=<value>]... [--home=<dir>] [--persist=<dir under the home>]... [<command> [<arg>...]]
run_docker_container() {
  local image=
  local tag=latest
  local dockerfile=
  # The home directory in the container, under which --persist keeps directories.
  local home=/root
  local -a env_args=()
  local -a persist_dirs=()
  OPTIND=1; while getopts _-: OPT
  do
    test "$OPT" = - && OPT="${OPTARG%%=*}" && OPTARG="${OPTARG#"$OPT"=}"
    case "$OPT" in
      (image) image="$OPTARG";;
      (tag) tag="$OPTARG";;
      (dockerfile) dockerfile="$OPTARG";;
      (home) home="$OPTARG";;
      (env) env_args+=(--env="$OPTARG");;
      (persist) persist_dirs+=("$OPTARG");;
      (?) return 1;;
      (*) echo "$0: illegal option -- $OPT" >&2; return 1;;
    esac
  done
  shift $((OPTIND-1))

  test -z "$image" && echo "Specify image name." >&2 && return 1
  if test -n "$dockerfile"
  then
    docker_build_if_outdated "$image" "$dockerfile" || return
  fi
  local -a volume_args=()
  local dir local_dir
  for dir in ${persist_dirs[@]+"${persist_dirs[@]}"}
  do
    local_dir="$PWD/.cache/$image-$dir"
    mkdir -p "$local_dir"
    volume_args+=(--volume="$local_dir:$home/$dir")
  done
  # --init runs tini as PID 1, so that zombie processes handed over to PID 1 are reaped.
  # Without it, the command itself becomes PID 1, and mise, for one, does not reap them.
  docker_run_auto_tty --init --rm --interactive \
    --volume="$PWD:/work" \
    ${volume_args[@]+"${volume_args[@]}"} \
    ${env_args[@]+"${env_args[@]}"} \
    "$image:$tag" "$@"
}

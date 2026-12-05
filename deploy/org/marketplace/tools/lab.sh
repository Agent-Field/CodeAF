#!/usr/bin/env bash
# The local lab: a long-lived builder container with hardware virtualisation, and four verbs to work with it.
#
#     lab.sh up                  build the builder image if it is missing and start the container (once)
#     lab.sh sync                copy this repository's deploy/org folder into the container, replacing the last copy
#     lab.sh exec CMD [ARGS...]  run a command in the container, in /work (stdin is passed through)
#     lab.sh get SRC DEST        copy a file or folder out of the container into DEST on this machine
#     lab.sh status              say what the lab has running
#
# WHY IT EXISTS: building and booting a machine image needs QEMU with /dev/kvm, and the person who builds one locally is often
# not in the `kvm` group and cannot install QEMU. The Docker daemon runs as root, so a container started with `--device /dev/kvm`
# can use it. Files go in and out as a tar stream through `docker cp -`, not through a bind mount: on a laptop where Docker
# Desktop's engine is on the other side of a VM boundary a path on this machine often does not exist for the daemon.
#
# The big files (the base image, the built disks) live in the named volume `mkt-scratch`, mounted at /scratch, so they survive the
# container and never cross the tar stream unless `get` is asked for them. Nothing here touches a cloud or needs a credential.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../../../.." && pwd)
container=${MKT_BUILDER:-mkt-builder}
image=${MKT_BUILDER_IMAGE:-mkt-builder:local}
volume=${MKT_SCRATCH_VOLUME:-mkt-scratch}

# Docker Desktop on Windows reaches a WSL distribution through `docker.exe` when the distribution has no socket of its own.
docker_cmd=${DOCKER:-}
if [ -z "$docker_cmd" ]; then
  if docker info >/dev/null 2>&1; then
    docker_cmd=docker
  elif command -v docker.exe >/dev/null 2>&1; then
    docker_cmd=docker.exe
  else
    echo "lab: no usable Docker: neither 'docker' nor 'docker.exe' answers" >&2
    exit 1
  fi
fi

running() { [ "$("$docker_cmd" inspect -f '{{.State.Running}}' "$container" 2>/dev/null | tr -d '\r')" = "true" ]; }

case "${1:-}" in
  up)
    if ! "$docker_cmd" image inspect "$image" >/dev/null 2>&1; then
      "$docker_cmd" build -t "$image" - <"$here/builder.Dockerfile"
    fi
    if running; then
      echo "lab: $container is already running"
    elif "$docker_cmd" inspect "$container" >/dev/null 2>&1; then
      "$docker_cmd" start "$container" >/dev/null
      echo "lab: started the existing $container"
    else
      # Three CPUs and 8 GB are a ceiling, not a reservation; the guest itself is sized separately (2 vCPU, 4 GB).
      "$docker_cmd" run -d --name "$container" --device /dev/kvm --cpus 3 --memory 8g \
        -v "$volume:/scratch" "$image" >/dev/null
      echo "lab: started $container with /dev/kvm and the volume $volume at /scratch"
    fi
    ;;
  sync)
    running || { echo "lab: $container is not running; run: lab.sh up" >&2; exit 1; }
    # The copy replaces the last one so a file deleted here is deleted there. Secrets never travel: no .env file is sent.
    "$docker_cmd" exec "$container" sh -c 'rm -rf /work/src && mkdir -p /work/src'
    tar -C "$repo" --exclude='deploy/org/.env' --exclude='deploy/org/.env.*' --exclude='.scratch' -cf - deploy/org .github/workflows 2>/dev/null |
      "$docker_cmd" cp - "$container:/work/src"
    echo "lab: synced deploy/org into $container:/work/src"
    ;;
  exec)
    shift
    running || { echo "lab: $container is not running; run: lab.sh up" >&2; exit 1; }
    "$docker_cmd" exec -i -w /work "$container" "$@"
    ;;
  get)
    [ "$#" -eq 3 ] || { echo "usage: lab.sh get SRC DEST" >&2; exit 2; }
    mkdir -p "$3"
    "$docker_cmd" cp "$container:$2" - | tar -x -C "$3"
    ;;
  status)
    "$docker_cmd" ps -a --filter "name=^${container}\$" --format '{{.Names}} {{.Status}}'
    "$docker_cmd" volume ls --filter "name=^${volume}\$" --format 'volume {{.Name}}'
    ;;
  *)
    sed -n '2,10p' "${BASH_SOURCE[0]}" >&2
    exit 2
    ;;
esac

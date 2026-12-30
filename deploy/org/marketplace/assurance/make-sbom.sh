#!/usr/bin/env bash
# Generate SPDX JSON for locked amd64 images and, optionally, an extracted root.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=assurance/image-lock.sh
source "$here/image-lock.sh"
lock=${1:?Usage: make-sbom.sh LOCK [OUTPUT-DIR] [EXTRACTED-ROOT]}
output=${2:-.scratch/receipts/C11/sbom}
root=${3:-}
mkdir -p "$output"
# Public digests can be read anonymously without a workstation credential helper.
registry_config=$(mktemp -d)
trap 'rm -rf "$registry_config"' EXIT
export DOCKER_CONFIG=$registry_config
unset DOCKER_AUTH_CONFIG
export SYFT_CHECK_FOR_APP_UPDATE=false
rows=$(image_refs "$lock")
while read -r key ref; do
  "$here/../scripts/wait-for-io.sh"
  temporary=$(mktemp "$output/.sbom.XXXXXXXX")
  if nice -n 19 ionice -c3 syft scan "registry:$ref" --platform linux/amd64 -o "spdx-json=$temporary"; then
    mv "$temporary" "$output/$key.spdx.json"
    printf 'PASS sbom %s %s\n' "$key" "$ref"
  else
    rm -f "$temporary"
    exit 1
  fi
done <<<"$rows"
if [[ -n $root ]]; then
  nice -n 19 ionice -c3 syft scan "dir:$root" -o "spdx-json=$output/rootfs.spdx.json"
  printf '%s\n' 'PASS sbom Extracted guest root.'
fi

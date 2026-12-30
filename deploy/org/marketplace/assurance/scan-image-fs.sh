#!/usr/bin/env bash
# Extract the VM package metadata in the lab and scan the resulting rootfs.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../../../.." && pwd)
lab=$here/../tools/lab.sh
if [[ -f "$repo/.scratch/env.sh" ]]; then
  # shellcheck source=/dev/null
  source "$repo/.scratch/env.sh"
fi
mkdir -p "$repo/.scratch"
exec 8>"$repo/.scratch/marketplace-lab.lock"
flock -n 8 || { printf '%s\n' 'A marketplace lab task is already running.' >&2; exit 1; }
image=${1:-/scratch/out/codeaf.qcow2}
output=${2:-"$repo/.scratch/receipts/C11"}
mkdir -p "$output"
"$lab" sync
# The lab uses its own paths and keeps the raw disk on its named volume.
# shellcheck disable=SC2016
remote=$("$lab" exec flock -n /scratch/marketplace/.vm.lock bash -c '
  set -euo pipefail
  scripts=/work/src/deploy/org/marketplace/scripts
  source "$scripts/disk-root.sh"
  work=$(mktemp -d /scratch/codeaf-rootfs.XXXXXXXX)
  discard_failed_extraction() { rm -rf -- "$work"; }
  trap discard_failed_extraction EXIT
  mkdir "$work/rootfs" "$work/baked-doc"
  printf "%s\n" "Flattening the image for the assurance scan." >&2
  nice -n 19 ionice -c3 qemu-img convert -O raw "$1" "$work/disk.raw"
  device=$(disk_root "$work/disk.raw")
  nice -n 19 ionice -c3 python3 -B "$scripts/extract-root.py" "$device" "$work/rootfs" assurance
  nice -n 19 ionice -c3 debugfs -R "rdump /usr/share/doc/codeaf $work/baked-doc" "$device" >&2
  test -s "$work/baked-doc/codeaf/THIRD_PARTY_NOTICES.md"
  test -d "$work/baked-doc/codeaf/licenses"
  test -s "$work/baked-doc/codeaf/sbom/rootfs.spdx.json"
  rm "$work/disk.raw"
  trap - EXIT
  printf "%s\n" "$work"
' _ "$image" | tr -d '\r')
if [[ ! $remote =~ ^/scratch/codeaf-rootfs\.[A-Za-z0-9]+$ ]]; then
  printf '%s\n' 'The lab did not return an extracted root directory.' >&2
  exit 1
fi
local_output=$(mktemp -d "$output/extracted.XXXXXXXX")
cleanup() {
  rm -rf "$local_output"
  "$lab" exec python3 -B -c 'import shutil, sys; shutil.rmtree(sys.argv[1])' "$remote"
}
trap cleanup EXIT
"$lab" get "$remote/rootfs" "$local_output"
"$lab" get "$remote/baked-doc/codeaf" "$output/baked-doc"
printf '%s\n' 'PASS assurance Baked notices, full license texts and SPDX files extracted from the disk.'
test -s "$local_output/rootfs/etc/os-release"
test -s "$local_output/rootfs/etc/lsb-release"
test -s "$local_output/rootfs/var/lib/dpkg/status"
mkdir "$local_output/registry-config"
# Use an anonymous database pull if the scanner needs to refresh its cache.
nice -n 19 ionice -c3 env -u DOCKER_AUTH_CONFIG DOCKER_CONFIG="$local_output/registry-config" trivy rootfs --scanners vuln,secret --ignorefile /dev/null --timeout 10m --list-all-pkgs --format json \
  --output "$output/rootfs.trivy.json" "$local_output/rootfs"
jq -e '.Metadata.OS.Family == "ubuntu" and any(.Results[]?; .Class == "os-pkgs")' \
  "$output/rootfs.trivy.json" >/dev/null
nice -n 19 ionice -c3 syft scan "dir:$local_output/rootfs" -o "spdx-json=$output/rootfs.spdx.json"
printf 'PASS scan Guest rootfs scan and SPDX SBOM saved.\n'

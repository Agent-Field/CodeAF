#!/usr/bin/env bash
# Check an offline qcow2 image or a prepared raw disk inside the local lab.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/disk-root.sh
source "$here/disk-root.sh"
image=${1:?Usage: policy-check-image.sh IMAGE.qcow2 [--cloud CLOUD]}
shift
fit=$(mktemp -d /scratch/codeaf-policy.XXXXXXXX)
trap 'rm -rf "$fit"' EXIT
if [[ $image == *.raw ]]; then
  raw=$image
else
  raw=$fit/disk.raw
  printf '%s\n' 'Flattening the qcow2 image for offline policy inspection.'
  nice -n 19 ionice -c3 qemu-img convert -O raw "$image" "$raw"
fi
device=$(disk_root "$raw")
mkdir "$fit/root"
nice -n 19 ionice -c3 python3 -B "$here/extract-root.py" "$device" "$fit/root" policy
"$here/policy-check.sh" --root "$fit/root" "$@"

#!/usr/bin/env bash
# Build a disposable KVM image in the existing lab and save the Packer receipt.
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
receipts=$repo/.scratch/receipts
mkdir -p "$receipts/C1"
tag=${ORG_TAG:-dev}
base=/scratch/base/ubuntu-24.04-server-cloudimg-amd64.img
expected=04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94
{
  "$lab" exec mkdir -p /scratch/marketplace/tools /scratch/marketplace/tmp /scratch/marketplace/cache
  "$lab" exec cat /scratch/base/dl.log
  printf '%s  %s\n' "$expected" "$base" | "$lab" exec nice -n 19 ionice -c3 sha256sum --check
  "$lab" sync
  "$lab" exec sh -c 'cat > /work/src/deploy/org/.env.example' <"$repo/deploy/org/.env.example"
  "$lab" exec sh -c 'cat > /scratch/marketplace/LICENSE' <"$repo/LICENSE"
  "$lab" exec sh -c 'cat > /scratch/marketplace/tools/syft && chmod 0755 /scratch/marketplace/tools/syft' <"$(command -v syft)"
  "$here/wait-for-io.sh"
  # The lab expands its own paths and positional arguments.
  # shellcheck disable=SC2016
  "$lab" exec flock -n /scratch/marketplace/.vm.lock bash -c '
    set -euo pipefail
    output=/scratch/out
    if [[ -e $output ]]; then
      mv "$output" "/scratch/out.previous.$(date +%s)"
    fi
    export PATH=/scratch/marketplace/tools:$PATH
    export TMPDIR=/scratch/marketplace/tmp
    export XDG_CACHE_HOME=/scratch/marketplace/cache
    export MKT_BUILD_DIR=/scratch/marketplace
    export MKT_CODEAF_LICENSE=/scratch/marketplace/LICENSE
    cd /work/src
    deploy/org/marketplace/scripts/build.sh --cloud qemu --org-tag "$@"
    if [[ -f $output/codeaf.qcow2 ]]; then
      qemu-img info --output=json "$output/codeaf.qcow2" |
        jq -e "select(.format == \"qcow2\" and .[\"backing-filename\"] == null)"
    fi
  ' _ "$tag" "$@"
} 2>&1 | stdbuf -oL tr -d '\r' | tee "$receipts/C1/qemu-build-$(date -u +%Y%m%dT%H%M%SZ).txt"

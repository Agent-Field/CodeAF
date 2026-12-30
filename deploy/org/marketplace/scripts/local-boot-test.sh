#!/usr/bin/env bash
# Boot disposable copies of the baked VM and save the C2 through C7 receipts.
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
case "${1:-}" in
  c2|c3|c4|c5|c6|c7) cases=("$1") ;;
  all) cases=(c2 c7 c4 c3 c5 c6) ;;
  *) printf '%s\n' 'Usage: local-boot-test.sh c2|c3|c4|c5|c6|c7|all [LAB-IMAGE]' >&2; exit 2 ;;
esac
image=${2:-/scratch/out/codeaf.qcow2}
receipts=$repo/.scratch/receipts
run=$(date -u +%Y%m%dT%H%M%SZ)
"$lab" exec mkdir -p "/scratch/marketplace/test-$run"
"$lab" sync
result=0
declare -A completion=(
  [c2]=c2-secrets [c3]=c3-acme [c4]=c4-persistence [c5]=c5-reboot [c6]=c6-offline [c7]=c7-baked
)
for test_case in "${cases[@]}"; do
  mkdir -p "$receipts/${test_case^^}"
  receipt=$receipts/${test_case^^}/$run.txt
  if ! {
    "$here/wait-for-io.sh" &&
    "$lab" exec flock -n /scratch/marketplace/.vm.lock python3 -B \
      /work/src/deploy/org/marketplace/scripts/reap-lab-processes.py \
      /work/src/deploy/org/marketplace/scripts/boot-in-lab.sh "$test_case" "$image" "/scratch/marketplace/test-$run"
  } 2>&1 | stdbuf -oL tr -d '\r' | tee "$receipt" ||
    ! grep -q "^PASS ${completion[$test_case]} " "$receipt"; then
    printf 'FAIL %s See the saved lab receipt.\n' "$test_case"
    result=1
    if [[ $test_case == c2 || $test_case == c7 ]]; then
      break
    fi
  fi
done
if ! "$lab" exec python3 -B -c '
from pathlib import Path
import shutil
import sys

root = Path(sys.argv[1])
if any(root.glob("*/qemu.pid")):
    sys.exit("A fixture still has a QEMU pidfile. Preserving its files.")
shutil.rmtree(root)
' "/scratch/marketplace/test-$run"; then
  result=1
fi
exit "$result"

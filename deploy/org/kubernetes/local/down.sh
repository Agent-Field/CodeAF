#!/usr/bin/env bash
# Explicit teardown only; up.sh and smoke.sh never delete the cluster or PVCs.
set -euo pipefail
source "$(dirname "$0")/common.sh"
if [[ "${1:-}" != --delete-cluster ]]; then
  echo 'To delete the local cluster AND all its data: down.sh --delete-cluster' >&2
  exit 2
fi
k3d cluster delete codeaf-org

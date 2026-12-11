#!/usr/bin/env bash
# No plan, cloud calls or cluster access. Provider downloads are the only network use.
set -euo pipefail
cd "$(dirname "$0")"
python3 test_smoke.py
./local_scripts_test.sh
./chart_test.sh
TF=${TF:-terraform} # TF=tofu checks the same roots with OpenTofu.
if ! command -v "$TF" >/dev/null; then echo "SKIP terraform: $TF is missing"; exit 0; fi
"$TF" fmt -check -recursive terraform
for root in local gke/cluster gke/app existing-cluster; do
  (
    cd "terraform/environments/$root"
    "$TF" init -backend=false -input=false -lockfile=readonly -no-color
    "$TF" validate -no-color
  )
  echo "PASS terraform $root"
done

#!/usr/bin/env bash
# Confirm the image still satisfies publication policy before it shuts down.
set -euo pipefail
cd /tmp/codeaf-build
audit_cloud=${CLOUD:?Packer must set CLOUD}
if [[ $audit_cloud == qemu ]]; then
  audit_cloud=none
else
  rm -f /usr/local/sbin/codeaf-build-shutdown
fi
bash ./policy-check.sh --cloud "$audit_cloud" --template codeaf.pkr.hcl --docs-dir assurance
cd /
rm -rf /tmp/codeaf-build

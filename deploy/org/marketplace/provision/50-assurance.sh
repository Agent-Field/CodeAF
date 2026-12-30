#!/usr/bin/env bash
# Generate the guest SBOM and install all publication notices before cleanup.
set -euo pipefail
cd /tmp/codeaf-build/assurance
install -d /usr/share/doc/codeaf/sbom
export SYFT_CHECK_FOR_APP_UPDATE=false
nice -n 19 ionice -c3 ./syft scan dir:/ \
  --exclude './var/lib/docker/**' --exclude './var/lib/containerd/**' --exclude './tmp/**' \
  --exclude './proc/**' --exclude './sys/**' --exclude './dev/**' --exclude './run/**' \
  -o spdx-json=sbom/rootfs.spdx.json
bash ./make-notices.sh sbom /usr/share/doc/codeaf ./LICENSE
install -m 0644 sbom/*.spdx.json /usr/share/doc/codeaf/sbom/

#!/usr/bin/env bash
# Install the marketplace overlay and the unchanged organization setup files.
set -euo pipefail
cd /tmp/codeaf-build
cp -a --no-preserve=ownership image/. /
install -m 0644 compose.yaml .env.example images.lock.env /opt/codeaf/
install -m 0755 setup.sh operator-link.sh /opt/codeaf/
for file in compose.yaml .env.example setup.sh operator-link.sh; do
  cmp "$file" "/opt/codeaf/$file"
done
install -d -m 0700 /var/lib/codeaf
systemctl daemon-reload

#!/usr/bin/env bash
# Lock root and enable the services without starting the stack during baking.
set -euo pipefail
passwd -l root
systemctl disable nftables.service
systemctl enable codeaf-metadata-block.service codeaf-ssh-hostkeys.service codeaf-firstboot.service codeaf.service
systemctl enable docker.service unattended-upgrades.service
systemctl start codeaf-metadata-block.service
install -m 0755 /tmp/codeaf-build/codeaf-build-shutdown /usr/local/sbin/codeaf-build-shutdown

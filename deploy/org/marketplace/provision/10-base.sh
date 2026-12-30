#!/usr/bin/env bash
# Update the Ubuntu guest and install the tools needed by the installed services.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
cloud-init status --wait || [[ $? == 2 ]]
apt-get -o Acquire::Retries=3 update
nice -n 19 ionice -c3 apt-get -o Acquire::Retries=3 -y dist-upgrade
packages=(nftables curl jq ca-certificates python3-yaml unattended-upgrades gpg)
if [[ $CLOUD == azure ]]; then
  packages+=(walinuxagent)
fi
apt-get -o Acquire::Retries=3 install -y --no-install-recommends "${packages[@]}"
if [[ $CLOUD == gcp ]]; then
  dpkg-query -W -f='${Status}\n' google-guest-agent | grep -Fx 'install ok installed'
fi
test ! -e /etc/cloud/cloud-init.disabled

#!/usr/bin/env bash
# Remove instance-specific build state without touching the baked images.
set -euo pipefail
if [[ $CLOUD == qemu || $CLOUD == gcp ]]; then
  passwd -l packer
fi
if [[ $CLOUD == gcp ]]; then
  # Prevent the build VM's metadata from reinstalling its SSH key after cleanup.
  for unit in google-guest-agent-manager.service google-guest-agent.service; do
    if systemctl is-active --quiet "$unit"; then
      systemctl stop "$unit"
    fi
  done
  rm -rf /home/packer
fi
systemctl stop docker.socket docker.service containerd.service
apt-get clean
rm -rf /var/lib/apt/lists/*
find /root /home /etc/ssh -type f \( -name authorized_keys -o -name authorized_keys2 -o \
  -name .bash_history -o -name .zsh_history -o -name .sh_history -o -name .ash_history -o -name .history -o \
  -name .python_history -o -name .lesshst -o -name .viminfo -o -name .node_repl_history -o -name .sqlite_history \) -delete
cloud-init clean --logs --seed
rm -f /etc/ssh/ssh_host_* /var/lib/systemd/random-seed
truncate -s 0 /etc/machine-id
if [[ -e /var/lib/dbus/machine-id && ! -L /var/lib/dbus/machine-id ]]; then
  rm -f /var/lib/dbus/machine-id
fi
if [[ $CLOUD == azure ]]; then
  find /var/lib/waagent -type f \( -iname '*.crt' -o -iname '*.pem' -o -iname '*.prv' -o -iname '*.p7m' -o -name ovf-env.xml \) -delete
fi
journalctl --rotate
journalctl --vacuum-time=1s
find /var/log -type f -exec truncate -s 0 {} +

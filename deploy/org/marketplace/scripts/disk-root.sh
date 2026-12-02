#!/usr/bin/env bash
# Locate the Ubuntu ext4 root in a flattened lab disk without attaching a device.
set -euo pipefail
disk_root() {
  local raw=$1 start sector candidate
  sector=$(sfdisk -J "$raw" | jq -er '.partitiontable.sectorsize')
  while read -r start; do
    candidate="$raw?offset=$((start * sector))"
    if debugfs -R 'stat /etc/passwd' "$candidate" 2>/dev/null | grep -q '^Inode:'; then
      printf '%s\n' "$candidate"
      return 0
    fi
  done < <(sfdisk -J "$raw" | jq -r '.partitiontable.partitions | sort_by(-.size)[] | .start')
  printf '%s\n' 'Could not locate the guest ext4 root.' >&2
  return 1
}

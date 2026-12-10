#!/usr/bin/env bash
# Let the local disk recover before starting an image download, build or boot.
set -euo pipefail
for ((attempt=0; attempt<60; attempt++)); do
  cat /proc/pressure/io
  if awk '/^some / {split($2, field, "="); exit !(field[2] <= 50)}' /proc/pressure/io; then
    exit 0
  fi
  sleep 30
done
printf '%s\n' 'I/O pressure stayed above the image build limit.' >&2
exit 1

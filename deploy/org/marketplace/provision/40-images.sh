#!/usr/bin/env bash
# Populate the guest's Docker cache without creating any service or volume.
set -euo pipefail
cd /tmp/codeaf-build
printf 'Images resolved from ORG_TAG=%s\n\n' "$ORG_TAG" > /opt/codeaf/IMAGES
while IFS='=' read -r key ref; do
  [[ -z $key || $key == '#'* ]] && continue
  if [[ ! $ref =~ ^[a-z0-9._/-]+@sha256:[a-f0-9]{64}$ ]]; then
    printf 'Invalid image digest for %s.\n' "$key" >&2
    exit 1
  fi
  bash ./wait-for-io.sh
  nice -n 19 ionice -c3 docker pull --platform linux/amd64 "$ref"
  revision=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$ref")
  printf '%s %s revision=%s\n' "$key" "$ref" "${revision:-unavailable}" >>/opt/codeaf/IMAGES
done </opt/codeaf/images.lock.env
cat /opt/codeaf/IMAGES

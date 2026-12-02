#!/usr/bin/env bash
# Resolve the published amd64-compatible image indexes before a marketplace build.
set -euo pipefail
if [[ $# != 1 || ! $1 =~ ^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$ ]]; then
  printf '%s\n' 'Usage: gen-images-lock.sh ORG_TAG' >&2
  exit 2
fi
tag=$1
accept='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json'
resolve() {
  local variable=$1 repo=$2 image_tag=$3 token headers digest
  token=$(curl -fsS --retry 2 --max-time 20 --get 'https://auth.docker.io/token' \
    --data-urlencode 'service=registry.docker.io' --data-urlencode "scope=repository:$repo:pull" | jq -er '.token')
  headers=$(curl -fsSI --retry 2 --max-time 30 -H "Authorization: Bearer $token" -H "Accept: $accept" \
    "https://registry-1.docker.io/v2/$repo/manifests/$image_tag")
  digest=$(awk 'tolower($1)=="docker-content-digest:" {sub(/\r$/, "", $2); print $2}' <<<"$headers")
  if [[ ! $digest =~ ^sha256:[a-f0-9]{64}$ ]]; then
    printf 'Could not resolve a registry digest for %s:%s.\n' "$repo" "$image_tag" >&2
    return 1
  fi
  printf '%s=%s@%s\n' "$variable" "$repo" "$digest"
}

printf '# Published image references resolved from ORG_TAG=%s.\n' "$tag"
resolve CODEAF_ORG_IMAGE agentfield/codeaf-org "$tag"
resolve AGENTFIELD_ORG_IMAGE agentfield/codeaf-org-agentfield "$tag"
resolve SWE_AF_ORG_IMAGE agentfield/codeaf-org-swe-af "$tag"
resolve PR_AF_ORG_IMAGE agentfield/codeaf-org-pr-af "$tag"
resolve CADDY_IMAGE library/caddy 2.11.9

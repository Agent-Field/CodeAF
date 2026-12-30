#!/usr/bin/env bash
# Read only the expected Docker Hub digests from a build's image lock.
set -euo pipefail
image_refs() {
  local key ref
  declare -A refs=()
  while IFS='=' read -r key ref; do
    case "$key" in
      ''|'#'*) continue ;;
      CODEAF_ORG_IMAGE|AGENTFIELD_ORG_IMAGE|SWE_AF_ORG_IMAGE|PR_AF_ORG_IMAGE|CADDY_IMAGE) ;;
      *) printf 'Unexpected key in image lock: %s\n' "$key" >&2; return 1 ;;
    esac
    if [[ ! $ref =~ ^[a-z0-9._/-]+@sha256:[a-f0-9]{64}$ || -v refs[$key] ]]; then
      printf 'Invalid or duplicated image digest for %s.\n' "$key" >&2
      return 1
    fi
    refs[$key]=$ref
  done <"$1"
  for key in CODEAF_ORG_IMAGE AGENTFIELD_ORG_IMAGE SWE_AF_ORG_IMAGE PR_AF_ORG_IMAGE CADDY_IMAGE; do
    if [[ ! -v refs[$key] ]]; then
      printf 'Missing image digest for %s.\n' "$key" >&2
      return 1
    fi
    printf '%s %s\n' "$key" "${refs[$key]}"
  done
}

#!/usr/bin/env bash
# Scan the locked image digests and record vulnerability and secret reports.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=assurance/image-lock.sh
source "$here/image-lock.sh"
fail_on_high=false
if [[ ${1:-} == --fail-on-high ]]; then
  fail_on_high=true
  shift
fi
lock=${1:?Usage: scan-images.sh [--fail-on-high] LOCK [OUTPUT-DIR]}
output=${2:-.scratch/receipts/C11/images}
mkdir -p "$output"
# Public digests can be read anonymously without a workstation credential helper.
registry_config=$(mktemp -d)
trap 'rm -rf "$registry_config"' EXIT
export DOCKER_CONFIG=$registry_config
unset DOCKER_AUTH_CONFIG
rows=$(image_refs "$lock")
failure=0
high=0
printf 'Image\tSeverity\tVulnerability\n'
while read -r key ref; do
  if "$here/../scripts/wait-for-io.sh" >&2 &&
    nice -n 19 ionice -c3 trivy image --image-src remote --platform linux/amd64 \
      --scanners vuln,secret --ignorefile /dev/null --timeout 10m --format json --output "$output/$key.json" "$ref"; then
    jq -r --arg key "$key" '
      [.Results[]?.Vulnerabilities[]? | select(.Severity == "CRITICAL" or .Severity == "HIGH") |
      [.Severity, .VulnerabilityID]] | unique[] | [$key, .[]] | @tsv' "$output/$key.json"
    if jq -e 'any(.Results[]?.Vulnerabilities[]?; .Severity == "HIGH" or .Severity == "CRITICAL")' "$output/$key.json" >/dev/null; then
      high=1
    fi
    printf 'PASS scan %s\n' "$key" >&2
  else
    failure=1
    printf 'FAIL scan %s\n' "$key" >&2
  fi
done <<<"$rows"
if $fail_on_high && (( high || failure )); then
  exit 1
fi

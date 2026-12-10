#!/usr/bin/env bash
# Build one marketplace image from a digest lock and accompanying attribution.
set -euo pipefail
umask 077
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../../../.." && pwd)
cloud="" tag=""
vars=()
while (( $# )); do
  case "$1" in
    --cloud) cloud=${2:?Missing cloud}; shift 2 ;;
    --org-tag) tag=${2:?Missing tag}; shift 2 ;;
    --var|-var) vars+=(-var "${2:?Missing k=v}"); shift 2 ;;
    *) printf 'Unknown build argument: %s\n' "$1" >&2; exit 2 ;;
  esac
done
case "$cloud" in
  aws) source=amazon-ebs ;;
  azure) source=azure-arm ;;
  gcp) source=googlecompute ;;
  qemu) source=qemu ;;
  *) printf '%s\n' 'Usage: build.sh --cloud aws|azure|gcp|qemu --org-tag TAG [--var k=v]' >&2; exit 2 ;;
esac
: "${tag:?Provide --org-tag TAG}"
scratch=${MKT_BUILD_DIR:-"$repo/.scratch/marketplace-build"}
mkdir -p "$scratch"
scratch=$(cd "$scratch" && pwd)
exec 9>"$scratch/.build.lock"
flock -n 9 || { printf '%s\n' 'A marketplace build is already running.' >&2; exit 1; }
stage=$(mktemp -d "$scratch/input.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
mkdir "$stage/sbom"
"$here/gen-images-lock.sh" "$tag" >"$stage/images.lock.env"
license=${MKT_CODEAF_LICENSE:-"$repo/LICENSE"}
install -m 0644 "$license" "$stage/LICENSE"
install -m 0644 "$here"/../assurance/make-notices.{sh,py} "$stage/"
install -m 0755 "$(command -v syft)" "$stage/syft"
for doc in README.md SUBMISSION.md; do
  if [[ -f "$here/../$doc" ]]; then
    install -m 0644 "$here/../$doc" "$stage/"
  fi
done
"$here/../assurance/make-sbom.sh" "$stage/images.lock.env" "$stage/sbom"
cp "$stage/images.lock.env" "$scratch/images.lock.env"
cd "$here/../packer"
packer init .
"$here/wait-for-io.sh"
runner=()
if [[ $cloud == qemu ]]; then
  runner=(python3 -B "$here/reap-lab-processes.py")
fi
nice -n 19 ionice -c3 "${runner[@]}" packer build -color=false -timestamp-ui -only="$source.codeaf" \
  -var "cloud=$cloud" -var "org_tag=$tag" -var "images_lock=$stage/images.lock.env" -var "assurance_dir=$stage" "${vars[@]}" .

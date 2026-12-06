#!/usr/bin/env bash
# Install checksummed marketplace validators or build tools on an amd64 Linux host.
set -euo pipefail
prefix=$HOME/.local/bin
mode=validate
while (( $# )); do
  case "$1" in
    --prefix) prefix=${2:?Missing install prefix}; shift 2 ;;
    --build) mode=build; shift ;;
    --assurance) mode=assurance; shift ;;
    *) printf '%s\n' 'Usage: install-tools.sh [--prefix DIR] [--build|--assurance]' >&2; exit 2 ;;
  esac
done
if [[ $(uname -s) != Linux || $(uname -m) != x86_64 ]]; then
  printf '%s\n' 'These marketplace tool checksums target amd64 Linux.' >&2
  exit 2
fi
mkdir -p "$prefix"
prefix=$(cd "$prefix" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"

fetch() {
  curl --proto '=https' -fsSL --retry 2 --max-time 180 "$1" -o "$2"
}

verify() {
  printf '%s  %s\n' "$1" "$2" | sha256sum --check
}

release_asset() {
  local base=$1 file=$2 sums=$3 digest
  fetch "$base/$file" "$file"
  fetch "$base/$sums" "$sums"
  digest=$(awk -v artifact="$file" '$2 == artifact || $2 == "*"artifact {print $1}' "$sums")
  [[ $digest =~ ^[a-fA-F0-9]{64}$ ]]
  verify "$digest" "$file"
}

hashicorp() {
  local name=$1 version=$2 file="${1}_${2}_linux_amd64.zip"
  release_asset "https://releases.hashicorp.com/$name/$version" "$file" "${name}_${version}_SHA256SUMS"
  unzip -qo "$file" "$name" -d programs
  install -m 0755 "programs/$name" "$prefix/$name"
}

install_syft() {
  local version=1.57.2 file=syft_1.57.2_linux_amd64.tar.gz
  release_asset "https://github.com/anchore/syft/releases/download/v$version" "$file" "syft_${version}_checksums.txt"
  tar -xzf "$file" syft
  install -m 0755 syft "$prefix/syft"
}

install_trivy() {
  local version=0.70.0 file=trivy_0.70.0_Linux-64bit.tar.gz
  release_asset "https://github.com/aquasecurity/trivy/releases/download/v$version" "$file" "trivy_${version}_checksums.txt"
  tar -xzf "$file" trivy
  install -m 0755 trivy "$prefix/trivy"
}

install_cfn_lint() {
  local version=1.60.1 wheel=cfn_lint-1.60.1-py3-none-any.whl url venv
  fetch "https://pypi.org/pypi/cfn-lint/$version/json" cfn-lint-release.json
  url=$(python3 -B -c 'import json,sys; print(next(x["url"] for x in json.load(sys.stdin)["urls"] if x["filename"] == sys.argv[1]))' \
    "$wheel" <cfn-lint-release.json)
  fetch "$url" "$wheel"
  verify 3c2b9390fc8f8328c8f5655caa254578b499028e725c198fdc3ba95bdf0aa004 "$wheel"
  venv=$prefix/../share/codeaf-marketplace/cfn-lint-$version
  python3 -m venv "$venv"
  "$venv/bin/python" -m pip install --disable-pip-version-check --no-input "$work/$wheel"
  ln -sfn "$venv/bin/cfn-lint" "$prefix/cfn-lint"
}

case "$mode" in
  validate)
    hashicorp packer 1.16.3
    hashicorp terraform 1.7.4
    file=shellcheck-v0.11.0.linux.x86_64.tar.xz
    fetch "https://github.com/koalaman/shellcheck/releases/download/v0.11.0/$file" "$file"
    verify 8c3be12b05d5c177a04c29e3c78ce89ac86f1595681cab149b65b97c4e227198 "$file"
    tar -xJf "$file" shellcheck-v0.11.0/shellcheck
    install -m 0755 shellcheck-v0.11.0/shellcheck "$prefix/shellcheck"
    install_cfn_lint
    ;;
  build)
    hashicorp packer 1.16.3
    install_syft
    ;;
  assurance)
    install_syft
    install_trivy
    ;;
esac
printf 'Installed marketplace %s tools in %s.\n' "$mode" "$prefix"

#!/usr/bin/env bash
# Install Docker CE after verifying the package repository's signing key.
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
install -d -m 0755 /etc/apt/keyrings /opt/codeaf
gnupghome=$(mktemp -d)
trap 'rm -rf "$gnupghome"' EXIT
curl -fsSL --retry 2 https://download.docker.com/linux/ubuntu/gpg >"$gnupghome/docker.asc"
fingerprint=$(gpg --batch --homedir "$gnupghome" --show-keys --with-colons "$gnupghome/docker.asc" |
  awk -F: '$1=="fpr" && !seen++ {print $10}')
if [[ $fingerprint != 9DC858229FC7DD38854AE2D88D81803C0EBFCD88 ]]; then
  printf '%s\n' 'Docker package repository key did not match its expected fingerprint.' >&2
  exit 1
fi
install -m 0644 "$gnupghome/docker.asc" /etc/apt/keyrings/docker.asc
cat >/etc/apt/sources.list.d/docker.sources <<'SOURCES'
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: noble
Components: stable
Architectures: amd64
Signed-By: /etc/apt/keyrings/docker.asc
SOURCES
apt-get -o Acquire::Retries=3 update
nice -n 19 ionice -c3 apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
  docker-ce docker-ce-cli containerd.io docker-compose-plugin docker-buildx-plugin
{
  docker version
  docker compose version
  docker buildx version
} | tee /opt/codeaf/VERSIONS

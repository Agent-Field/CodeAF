#!/usr/bin/env bash
# Prove each policy failure independently using disposable files without a VM.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root=$work/root

make_clean() {
  rm -rf "$root"
  mkdir -p "$root"/{etc/ssh/sshd_config.d,etc/cloud,etc/profile.d,home/ubuntu,root,opt/codeaf,var/log,var/lib/dbus,var/lib/cloud/{instances,data},var/lib/docker/{containers,volumes/demo/_data,image/overlay2/imagedb/content/sha256},var/lib/dpkg,var/lib/waagent,usr/sbin}
  printf '%s\n' 'root:x:0:0:root:/root:/bin/bash' 'ubuntu:x:1000:1000::/home/ubuntu:/bin/bash' >"$root/etc/passwd"
  printf '%s\n' 'root:!:0:0:0:0:::' 'ubuntu:*:0:0:0:0:::' >"$root/etc/shadow"
  printf '%s\n' 'Include /etc/ssh/sshd_config.d/*.conf' 'PasswordAuthentication yes' >"$root/etc/ssh/sshd_config"
  printf '%s\n' 'PasswordAuthentication no' 'KbdInteractiveAuthentication no' 'PermitRootLogin no' >"$root/etc/ssh/sshd_config.d/10-codeaf.conf"
  printf '%s\n' 'system_info:' '  default_user:' '    name: ubuntu' '    sudo: ALL' >"$root/etc/cloud/cloud.cfg"
  # The guest shell would expand this local variable if it sourced the fixture.
  # shellcheck disable=SC2016
  printf '%s\n' 'key=${line%%=*}' >"$root/etc/profile.d/cloud-locale.sh"
  touch "$root/etc/machine-id" "$root/usr/sbin/waagent"
  ln -s /etc/machine-id "$root/var/lib/dbus/machine-id"
  printf '%s\n' 'Package: google-guest-agent' 'Status: install ok installed' >"$root/var/lib/dpkg/status"
  printf '%s\n' '--licenses LICENSE' >"$work/SUBMISSION.md"
  printf '%s\n' '{"Images":[{"ImdsSupport":"v2.0"}]}' >"$work/ami.json"
  cp "$here/../packer/codeaf.pkr.hcl" "$work/build.pkr.hcl"
}

verify() {
  local cloud=$1 expected=${2:-} rc=0 actual
  "$here/policy-check.sh" --root "$root" --cloud "$cloud" --template "$work/build.pkr.hcl" \
    --ami-json "$work/ami.json" --docs-dir "$work" >"$work/report" || rc=$?
  actual=$(awk '$1 == "FAIL" {print $2}' "$work/report")
  if { [[ -z $expected && $rc == 0 ]] || [[ -n $expected && $rc == 1 && $actual == "$expected" ]]; } && [[ $actual == "$expected" ]]; then
    printf 'PASS %s %s\n' "${expected:-clean}" "Policy fixture ($cloud)."
  else
    cat "$work/report"
    printf 'FAIL %s Expected this policy result (exit %s).\n' "${expected:-clean}" "$rc"
    exit 1
  fi
}

for cloud in none aws azure gcp; do
  make_clean
  verify "$cloud"
done

while read -r cloud id; do
  make_clean
  case "$id" in
    authorized-keys)
      printf 'AuthorizedKeysFile /etc/ssh/custom-%%u\n' >>"$root/etc/ssh/sshd_config"
      touch "$root/etc/ssh/custom-ubuntu" ;;
    host-keys) touch "$root/etc/ssh/ssh_host_ed25519_key" ;;
    sshd-auth) printf 'PasswordAuthentication yes\n' >"$root/etc/ssh/sshd_config.d/00-first.conf" ;;
    root-locked) sed -i '/^root:/d' "$root/etc/shadow" ;;
    password-hashes) sed -i 's/ubuntu:\*/ubuntu:/' "$root/etc/shadow" ;;
    history) printf 'echo test\n' >"$root/home/ubuntu/.bash_history" ;;
    cloud-init) ln -s instances/old "$root/var/lib/cloud/instance" ;;
    machine-id) printf 'old\n' >"$root/etc/machine-id" ;;
    secret-shapes) printf '%s%s\n' AKIA 0123456789ABCDEF >"$root/etc/fixture" ;;
    host-env) printf 'EXAMPLE_TOKEN=fixture\n' >"$root/etc/environment" ;;
    image-env) printf '%s\n' '{"config":{"Env":["EXAMPLE_SECRET=fixture"]}}' >"$root/var/lib/docker/image/overlay2/imagedb/content/sha256/fixture" ;;
    stack-state) touch "$root/var/lib/docker/volumes/demo/_data/state" ;;
    sudo-user) printf 'system_info: {}\n' >"$root/etc/cloud/cloud.cfg" ;;
    aws-imds) sed -i 's/http_tokens.*"required"/http_tokens = "optional"/' "$work/build.pkr.hcl" ;;
    aws-ami-imds) printf '%s\n' '{"ImdsSupport":"v1.0"}' >"$work/ami.json" ;;
    azure-agent) rm "$root/usr/sbin/waagent" ;;
    azure-state) touch "$root/var/lib/waagent/Certificates.pem" ;;
    azure-deprovision) sed -i 's/-deprovision+user/-deprovision/' "$work/build.pkr.hcl" ;;
    gcp-agent) rm "$root/var/lib/dpkg/status" ;;
    gcp-license) rm "$work/SUBMISSION.md" ;;
  esac
  verify "$cloud" "$id"
done <<'CASES'
none authorized-keys
none host-keys
none sshd-auth
none root-locked
none password-hashes
none history
none cloud-init
none machine-id
none secret-shapes
none host-env
none image-env
none stack-state
none sudo-user
aws aws-imds
aws aws-ami-imds
azure azure-agent
azure azure-state
azure azure-deprovision
gcp gcp-agent
gcp gcp-license
CASES

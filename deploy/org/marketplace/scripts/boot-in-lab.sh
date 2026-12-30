#!/usr/bin/env bash
# Drive one KVM fixture at a time from the lab while keeping its logs secret-safe.
set -euo pipefail
umask 077
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=scripts/disk-root.sh
source "$here/disk-root.sh"
test_case=$1
pristine=$(realpath "$2")
work=$3
port=22225
vm_dir=
key=$work/test-key
if [[ ! -f $key ]]; then
  ssh-keygen -q -t ed25519 -N '' -f "$key"
fi
ssh_guest() {
  ssh -q -p "$port" -i "$key" -o BatchMode=yes -o IdentitiesOnly=yes \
    -o ConnectTimeout=3 -o StrictHostKeyChecking=accept-new \
    -o "UserKnownHostsFile=$vm_dir/known_hosts" ubuntu@127.0.0.1 "$@"
}

guest_script() {
  # Read the entire fixture before compose can read from the SSH input stream.
  ssh_guest 'sudo python3 -c "import subprocess, sys; raise SystemExit(subprocess.call([\"/bin/bash\", \"-e\", \"-c\", sys.stdin.read()], stdin=subprocess.DEVNULL))"'
}

qmp() {
  python3 -B - "$vm_dir/qmp" "$1" <<'PY'
import json
import socket
import sys

with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as qmp:
    qmp.settimeout(5)
    qmp.connect(sys.argv[1])
    with qmp.makefile("rwb", buffering=0) as stream:
        stream.readline()
        for command in ("qmp_capabilities", sys.argv[2]):
            stream.write(json.dumps({"execute": command}).encode() + b"\r\n")
            while True:
                line = stream.readline()
                if not line or "return" in json.loads(line):
                    break
PY
}

stop_vm() {
  if [[ -z $vm_dir || ! -S $vm_dir/qmp ]]; then
    return
  fi
  ssh_guest sudo poweroff >/dev/null 2>&1 || qmp system_powerdown || true
  # The stack has up to 120 seconds to stop before the guest flushes its disk.
  for ((attempt=0; attempt<240; attempt++)); do
    [[ -e $vm_dir/qemu.pid ]] || return 0
    sleep 1
  done
  if [[ -S $vm_dir/qmp ]]; then
    qmp quit || true
  fi
  printf '%s\n' 'The lab VM required a forced shutdown.' >&2
  for ((attempt=0; attempt<10; attempt++)); do
    [[ -e $vm_dir/qemu.pid ]] || break
    sleep 1
  done
  return 1
}

finish() {
  local code=$?
  if (( code )) && [[ -n $vm_dir && -S $vm_dir/qmp ]]; then
    ssh_guest 'systemctl is-active codeaf-firstboot codeaf docker; sudo journalctl -u codeaf-firstboot -u codeaf -u codeaf-metadata-block -n 100 --no-pager' || true
    tail -60 "$vm_dir/serial.log" || true
  fi
  stop_vm || code=1
  if (( code )); then
    printf 'FAIL %s Lab fixture failed.\n' "$test_case"
  fi
  exit "$code"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

boot() {
  local name=$1 mode=$2 nic='user,model=virtio-net-pci'
  vm_dir=$work/$name
  mkdir -p "$vm_dir/seed"
  printf 'instance-id: %s\npublic-keys:\n  - %s\n' \
    "$name" "$(<"$key.pub")" >"$vm_dir/seed/meta-data"
  case "$mode" in
    internal)
      cat >"$vm_dir/seed/user-data" <<'CONFIG'
#cloud-config
codeaf:
  domain: codeaf.localtest.me
  tls: internal
  openrouter_api_key: fixture-router-011
  gh_token: fixture-github-012
CONFIG
      ;;
    metadata-only) ;;
    offline|empty)
      # NoCloud requires the filename even when the operator supplies no user data.
      : >"$vm_dir/seed/user-data"
      ;;
  esac
  if [[ $mode == offline ]]; then
    nic+=',restrict=on'
  fi
  xorriso -as mkisofs -volid cidata -joliet -rock -o "$vm_dir/seed.iso" "$vm_dir/seed" >/dev/null 2>&1
  nice -n 19 ionice -c3 qemu-img create -f qcow2 -F qcow2 -b "$pristine" "$vm_dir/overlay.qcow2"
  "$here/wait-for-io.sh"
  nice -n 19 ionice -c3 qemu-system-x86_64 \
    -accel kvm -cpu host -smp 2 -m "${MKT_QEMU_MEMORY:-4096}" -display none \
    -serial "file:$vm_dir/serial.log" -daemonize -pidfile "$vm_dir/qemu.pid" \
    -qmp "unix:$vm_dir/qmp,server=on,wait=off" \
    -drive "file=$vm_dir/overlay.qcow2,if=virtio,format=qcow2" \
    -drive "file=$vm_dir/seed.iso,media=cdrom,readonly=on" \
    -nic "$nic,hostfwd=tcp:127.0.0.1:$port-:22"
  printf 'Booted %s under KVM.\n' "$name"
  wait_for_ssh "$mode"
}

wait_for_ssh() {
  local mode=$1 deadline=$((SECONDS + 105)) attempt
  for ((attempt=0; SECONDS < deadline; attempt++)); do
    # The serial result is sufficient when cloud-init declines the metadata-only disc.
    if [[ $mode == metadata-only ]] &&
      grep -aq 'Datasource DataSourceNone' "$vm_dir/serial.log" &&
      grep -aqF 'All six default codeaf services are healthy.' "$vm_dir/serial.log"; then
      return 1
    fi
    if ssh_guest true >/dev/null 2>&1; then
      return
    fi
    if (( attempt % 6 == 0 )); then
      printf 'Waiting for the cloud-init SSH login.\n'
    fi
    sleep 3
  done
  printf 'The cloud-init SSH login did not respond.\n' >&2
  return 1
}

healthy() {
  guest_script <<'GUEST'
set -euo pipefail
source /usr/local/lib/codeaf/common.sh
deadline=$((SECONDS + 900))
while (( SECONDS < deadline )); do
  case $(systemctl is-active codeaf.service || true) in
    active) break ;;
    failed) exit 1 ;;
    inactive)
      if ! systemctl list-jobs codeaf.service --no-legend | grep -Fq codeaf.service; then
        printf '%s\n' 'The codeaf service has no pending startup job.' >&2
        exit 1
      fi ;;
  esac
  sleep 5
done
systemctl is-active codeaf.service
compose ps
compose ps --format json | jq -se '
  flatten | map(select(.Service != "caddy")) | sort_by(.Service) |
  map([.Service, .Health]) == [
    ["agentfield","healthy"], ["codeaf","healthy"], ["pr-af","healthy"],
    ["relay","healthy"], ["runner","healthy"], ["swe-af","healthy"]
  ]'
GUEST
  printf 'PASS %s All six default services are healthy and hosted chats are off.\n' "$test_case"
}

secret_hashes() {
  guest_script <<'GUEST'
set -euo pipefail
for name in AGENTFIELD_API_KEY CODEAF_SERVER_KEY CODEAF_HOSTED_SECRET CODEAF_FACTORY_TOKEN; do
  printf '%s ' "$name"
  awk -v key="$name" '
    index($0,key "=")==1 && length($0)>length(key)+1 { print substr($0,length(key)+2); found=1 }
    END { exit !found }' /opt/codeaf/.env | sha256sum
done
for file in /etc/ssh/ssh_host_*.pub; do
  ssh-keygen -lf "$file" | awk '{print $NF, $2}'
done
GUEST
}

reboot_guest() {
  local before after=
  before=$(ssh_guest cat /proc/sys/kernel/random/boot_id)
  "$here/wait-for-io.sh"
  ssh_guest sudo reboot || true
  for ((attempt=0; attempt<90; attempt++)); do
    after=$(ssh_guest cat /proc/sys/kernel/random/boot_id 2>/dev/null) || true
    [[ -n $after && $after != "$before" ]] && return 0
    sleep 3
  done
  printf '%s\n' 'Reboot was never observed.' >&2
  return 1
}

metadata_fixture() {
  guest_script <"$here/metadata-fixture.sh"
}

audit_image() {
  "$here/policy-check-image.sh" "$1"
}

case "$test_case" in
  c2)
    if ! boot c2-metadata-only metadata-only; then
      grep -a 'Datasource DataSourceNone' "$vm_dir/serial.log"
      if grep -aF 'All six default codeaf services are healthy.' "$vm_dir/serial.log"; then
        printf '%s\n' 'PASS c2-metadata-only Stack readiness reached the console with only the metadata file.'
      fi
      stop_vm
      printf '%s\n' 'NoCloud did not accept the metadata-only seed. Retrying with a zero-byte user-data file and identical metadata fields.'
      boot c2-first empty
    fi
    healthy
    guest_script <<'GUEST'
set -euo pipefail
[[ $(stat -c %a:%U /root/codeaf-operator-link) == 600:root ]]
grep -q '^codeaf://factory/join?' /root/codeaf-operator-link
printf '%s\n' 'PASS c2-operator The first operator link is owned by root with mode 0600.'
/etc/update-motd.d/90-codeaf | awk '
  /Claim the organization/ { claim=1 }
  /^codeaf:\/\// { link=1 }
  END { if (claim && link) print "PASS c2-motd Login message includes the still-claimable link."; else exit 1 }'
test -e /var/lib/codeaf/firstboot.done
GUEST
    first=$vm_dir
    secret_hashes | tee "$work/first.hashes"
    stop_vm
    boot c2-second empty
    healthy
    secret_hashes | tee "$work/second.hashes"
    paste "$work/first.hashes" "$work/second.hashes" | awk -F '\t' '
      { split($1, first, " "); split($2, second, " "); if (first[1] != second[1] || first[2] == second[2]) exit 1 }
      END { if (NR < 5) exit 1 }'
    printf '%s\n' 'PASS c2-secrets Both overlays generated independent secrets and SSH host keys.'
    printf '%s\n' "$first/overlay.qcow2" >"$work/booted-image"
    ;;
  c7)
    boot c7-offline offline
    healthy
    guest_script <<'GUEST'
set -euo pipefail
source /usr/local/lib/codeaf/common.sh
if curl --noproxy '*' -sS -m 5 -o /dev/null https://registry-1.docker.io/v2/; then
  exit 1
fi
test ! -e /deploy/org/codeaf.Dockerfile
compose config --format json | jq -e '
  ["codeaf","relay","agentfield","runner","swe-af","pr-af"] as $services |
  .services as $config |
  all($services[]; $config[.] | .pull_policy == "never" and .build == null and
    (.image | test("@sha256:[a-f0-9]{64}$")))
' >/dev/null
systemctl show -p ExecStart codeaf.service | grep -F -- '--no-build --pull never'
journal=$(journalctl -b -u docker.service -u codeaf.service --no-pager)
if grep -Ei 'pulling|pull complete|downloaded newer image|building image' <<<"$journal"; then
  exit 1
fi
printf '%s\n' 'PASS c7-baked Registry access failed and startup used only the baked digests.'
GUEST
    ;;
  c4)
    boot c4-reboot empty
    healthy
    secret_hashes >"$work/c4-before"
    ssh_guest 'sudo sha256sum /root/codeaf-operator-link; sudo stat -c "%i %Y" /var/lib/codeaf/firstboot.done' >>"$work/c4-before"
    reboot_guest
    healthy
    secret_hashes >"$work/c4-after"
    ssh_guest 'sudo sha256sum /root/codeaf-operator-link; sudo stat -c "%i %Y" /var/lib/codeaf/firstboot.done' >>"$work/c4-after"
    cmp "$work/c4-before" "$work/c4-after"
    cat "$work/c4-after"
    ssh_guest 'sudo journalctl -b -u codeaf-firstboot.service --no-pager' >"$work/c4-journal.txt"
    cat "$work/c4-journal.txt"
    if grep -Fq 'Configuring the codeaf instance.' "$work/c4-journal.txt"; then
      exit 1
    fi
    printf '%s\n' 'PASS c4-persistence Reboot preserved the instance secrets, SSH identity, marker and operator link.'
    ;;
  c3)
    boot c3-https internal
    healthy
    guest_script <<'GUEST'
set -euo pipefail
source /usr/local/lib/codeaf/common.sh
ca=$(mktemp)
trap 'rm -f "$ca"' EXIT
for ((attempt=0; attempt<20; attempt++)); do
  if compose exec -T caddy cat /data/caddy/pki/authorities/local/root.crt >"$ca" 2>/dev/null &&
    about=$(curl --noproxy '*' --cacert "$ca" --resolve codeaf.localtest.me:443:127.0.0.1 \
      -fsS -m 5 https://codeaf.localtest.me/v1/about); then
    break
  fi
  sleep 2
done
jq -e '.scheme == "https" | select(.)' <<<"${about:-}" >/dev/null
python3 - <<'PY'
from pathlib import Path
from urllib.parse import parse_qs, unquote, urlsplit

link = Path("/root/codeaf-operator-link").read_text()
assert "https://codeaf.localtest.me" in unquote(link)
assert parse_qs(urlsplit(link.strip()).query)["operator"] == ["true"]
PY
grep -Fx 'CODEAF_TRUSTED_PROXIES=172.16.0.0/12' /opt/codeaf/.env
for name in OPENROUTER_API_KEY GH_TOKEN; do
  case "$name" in
    OPENROUTER_API_KEY) fixture=fixture-router-011 ;;
    GH_TOKEN) fixture=fixture-github-012 ;;
  esac
  expected=$(printf '%s\n' "$fixture" | sha256sum)
  actual=$(awk -v name="$name" 'index($0,name "=")==1 {print substr($0,length(name)+2)}' /opt/codeaf/.env | sha256sum)
  [[ $actual == "$expected" ]]
done
for service in codeaf runner swe-af pr-af; do
  for name in OPENROUTER_API_KEY GH_TOKEN; do
    [[ $service == codeaf && $name == GH_TOKEN ]] && continue
    expected=$(awk -v name="$name" 'index($0,name "=")==1 {print substr($0,length(name)+2)}' /opt/codeaf/.env | sha256sum)
    actual=$(compose exec -T "$service" printenv "$name" | sha256sum)
    [[ $actual == "$expected" ]]
    printf 'PASS c3-env %s %s %s\n' "$service" "$name" "$actual"
  done
done
printf '%s\n' 'PASS c3-https Caddy CA trusted, about scheme https, operator link names the DNS host.'
python3 -B - <<'PYCLAIM' | curl --noproxy '*' --cacert "$ca" --resolve codeaf.localtest.me:443:127.0.0.1 \
  -fsS -m 15 -H 'Content-Type: application/json' --data-binary @- https://codeaf.localtest.me/v1/factory-access | \
  jq -e '.state == "joined"' >/dev/null
import json
from pathlib import Path
import secrets

print(json.dumps({
    "verb": "sign_up",
    "link": Path("/root/codeaf-operator-link").read_text().strip(),
    "username": "marketplace-fixture",
    "password": secrets.token_urlsafe(32),
}))
PYCLAIM
/etc/update-motd.d/90-codeaf | awk '
  /^The organization is claimed\.$/ { claimed=1 }
  /^codeaf:\/\// { link=1 }
  END { if (claimed && !link) print "PASS c3-claimed Login message hides the spent operator link."; else exit 1 }'
python3 -B /usr/local/lib/codeaf/config.py --tls acme
grep -F 'acme-v02.api.letsencrypt.org' /opt/codeaf/Caddyfile
compose run --rm --no-deps caddy caddy validate --adapter caddyfile --config /etc/caddy/Caddyfile
printf '%s\n' 'PASS c3-acme Pinned Caddy validated the ACME Caddyfile.'
GUEST
    ;;
  c5)
    boot c5-metadata empty
    healthy
    metadata_fixture
    reboot_guest
    healthy
    metadata_fixture
    printf '%s\n' 'PASS c5-reboot Forwarded metadata remained blocked after reboot.'
    ;;
  c6)
    # Audit the flattened copy before planting violations so the pristine disk is read only once.
    dirty=$work/dirty.raw
    printf '%s\n' 'Flattening the pristine qcow2 for read-only audit and subsequent dirty fixtures.'
    nice -n 19 ionice -c3 qemu-img convert -O raw "$pristine" "$dirty"
    audit_image "$dirty" | tee "$work/c6-pristine.txt"
    if [[ ! -s $work/booted-image ]]; then
      boot c6-booted empty
      healthy
      printf '%s\n' "$vm_dir/overlay.qcow2" >"$work/booted-image"
      stop_vm
    fi
    if audit_image "$(<"$work/booted-image")" >"$work/c6-booted.txt"; then
      exit 1
    fi
    cat "$work/c6-booted.txt"
    for id in authorized-keys host-keys machine-id cloud-init; do
      grep -q "^FAIL $id " "$work/c6-booted.txt"
    done
    root_device=$(disk_root "$dirty")
    printf 'ssh-ed25519 fixture\n' >"$work/key.txt"
    printf 'echo fixture\n' >"$work/history.txt"
    printf '%s%s\n' AKIA 0123456789ABCDEF >"$work/shape.txt"
    cat >"$work/dirty.commands" <<COMMANDS
mkdir /root/.ssh
write $work/key.txt /root/.ssh/authorized_keys
write $work/history.txt /root/.bash_history
write $work/shape.txt /etc/fixture-credential
write $work/key.txt /etc/ssh/ssh_host_fixture_key
COMMANDS
    debugfs -w -f "$work/dirty.commands" "$root_device"
    if audit_image "$dirty" >"$work/c6-dirty.txt"; then
      exit 1
    fi
    rm -f "$dirty"
    cat "$work/c6-dirty.txt"
    actual=$(awk '/^FAIL / {print $2}' "$work/c6-dirty.txt" | sort)
    [[ $actual == $'authorized-keys\nhistory\nhost-keys\nsecret-shapes' ]]
    printf '%s\n' 'PASS c6-offline The pristine image passed and both deliberate failures were detected.'
    ;;
esac

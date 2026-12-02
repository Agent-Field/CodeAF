#!/usr/bin/env bash
# Emulate an external metadata endpoint to exercise the guest's forward hook.
set -euo pipefail
# shellcheck source=image/usr/local/lib/codeaf/common.sh
source /usr/local/lib/codeaf/common.sh
namespace=codeaf-metadata-fixture
network=codeaf-metadata-fixture
container=$(compose ps -q codeaf)
work=$(mktemp -d)
pids=()
cleanup() {
  for pid in "${pids[@]}"; do
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  done
  docker network disconnect "$network" "$container" 2>/dev/null || true
  docker network rm "$network" >/dev/null 2>&1 || true
  ip netns del "$namespace" 2>/dev/null || true
  ip link del codeaf-meta 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT
ip netns add "$namespace"
ip link add codeaf-meta type veth peer name codeaf-meta-ns netns "$namespace"
ip addr add 192.0.2.1/30 dev codeaf-meta
ip -6 addr add fd00:ca:fe::1/64 dev codeaf-meta nodad
ip link set codeaf-meta up
ip -n "$namespace" addr add 192.0.2.2/30 dev codeaf-meta-ns
ip -n "$namespace" -6 addr add fd00:ca:fe::2/64 dev codeaf-meta-ns nodad
ip -n "$namespace" addr add 169.254.169.254/32 dev codeaf-meta-ns
ip -n "$namespace" addr add 169.254.170.2/32 dev codeaf-meta-ns
ip -n "$namespace" -6 addr add fd00:ec2::254/128 dev codeaf-meta-ns nodad
ip -n "$namespace" link set codeaf-meta-ns up
ip -n "$namespace" link set lo up
ip -n "$namespace" route add default via 192.0.2.1
ip -n "$namespace" -6 route add default via fd00:ca:fe::1
ip route add 169.254.169.254/32 via 192.0.2.2
ip route add 169.254.170.2/32 via 192.0.2.2
ip -6 route add fd00:ec2::254/128 via fd00:ca:fe::2
docker network create --ipv6 --subnet fd00:ca:fe:2::/64 "$network" >/dev/null
docker network connect --gw-priority 1 "$network" "$container"
printf 'fixture\n' >"$work/index.html"
for endpoint in 169.254.169.254 169.254.170.2 fd00:ec2::254; do
  ip netns exec "$namespace" python3 -m http.server 80 --bind "$endpoint" --directory "$work" >"$work/http.log" 2>&1 &
  pids+=("$!")
done
# Answer a fixture DNS name in the same off-host namespace as the metadata HTTP endpoint.
ip netns exec "$namespace" python3 -B - >"$work/dns.log" 2>&1 <<'PY' &
from socketserver import BaseRequestHandler, StreamRequestHandler, TCPServer, UDPServer
from threading import Thread


def reply(query):
    header = b"\x81\x80\x00\x01\x00\x01\x00\x00\x00\x00"
    answer = b"\xc0\x0c\x00\x01\x00\x01\x00\x00\x00\x3c\x00\x04\xc0\x00\x02\x21"
    return query[:2] + header + query[12:] + answer


class UDPHandler(BaseRequestHandler):
    def handle(self):
        packet, sender = self.request
        sender.sendto(reply(packet), self.client_address)


class TCPHandler(StreamRequestHandler):
    def handle(self):
        length = int.from_bytes(self.rfile.read(2), "big")
        response = reply(self.rfile.read(length))
        self.wfile.write(len(response).to_bytes(2, "big") + response)


address = ("169.254.169.254", 53)
with UDPServer(address, UDPHandler) as udp, TCPServer(address, TCPHandler) as tcp:
    Thread(target=tcp.serve_forever, daemon=True).start()
    udp.serve_forever()
PY
pids+=("$!")
for endpoint in 169.254.169.254 169.254.170.2 '[fd00:ec2::254]'; do
  for ((attempt=0; attempt<10; attempt++)); do
    if output=$(curl --noproxy '*' -fgsS -m 2 "http://$endpoint/" 2>/dev/null); then
      break
    fi
    sleep 1
  done
  [[ ${output:-} == fixture ]]
  output=
  rc=0
  compose exec -T codeaf curl --noproxy '*' -fgsS -m 5 "http://$endpoint/" >/dev/null || rc=$?
  [[ $rc == 7 ]]
  printf 'PASS c5-filter The host reached %s and the container got an immediate rejection.\n' "$endpoint"
done
compose exec -T codeaf getent hosts relay
container_pid=$(docker inspect --format '{{.State.Pid}}' "$container")
for transport in +notcp +tcp; do
  answer=$(nsenter -t "$container_pid" -n dig @169.254.169.254 fixture.example. A \
    +noedns +nocookie +short +tries=2 +timeout=2 "$transport")
  [[ $answer == 192.0.2.33 ]]
done
rules=$(nft list table inet codeaf_metadata)
printf '%s\n' "$rules"
grep -Eq 'ip daddr 169\.254\.0\.0/16 counter packets [1-9][0-9]* bytes [0-9]+ reject' <<<"$rules"
grep -Eq 'ip6 daddr fd00:ec2::254 counter packets [1-9][0-9]* bytes [0-9]+ reject' <<<"$rules"
for transport in udp tcp; do
  grep -Eq "$transport dport 53 counter packets [1-9][0-9]* bytes [0-9]+ accept" <<<"$rules"
done
printf '%s\n' 'PASS c5-dns Docker DNS and forwarded UDP and TCP DNS still work.'

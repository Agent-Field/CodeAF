#!/usr/bin/env bash
# Runs the compose smoke sections inside pods, retaining each service's PVC across replacement.
set -euo pipefail
source "$(dirname "$0")/common.sh"
[[ $(k get deployment modelstub -o jsonpath='{.spec.replicas}') == 1 ]] || { echo 'Stub deployment required: refusing to run a potentially paid smoke test.' >&2; exit 2; }
# Test the checkout's smoke script, including fixes newer than a published image.
for pod in runner-0 codeaf-0; do
  k cp "$LOCAL_DIR/../../scripts/smoke.py" "$pod:/tmp/codeaf-kubernetes-smoke.py"
done
bad=0
run() {
  local pod=$1 section=$2
  shift 2
  if k exec -i "$pod" -- setpriv --reuid=10001 --regid=10001 --clear-groups \
    env ORG_URL=http://127.0.0.1:8787 "$@" python3 -c '
import os,runpy,sys
# runner sections reach the server over its Service, org sections use loopback for password sign-in.
if sys.argv[1] in ("control", "job", "after"): os.environ["ORG_URL"]="http://codeaf:8787"
args=["smoke.py",sys.argv[1]]
if sys.argv[1]=="org": args += ["--operator-link",sys.stdin.read().strip()]
sys.argv=args
module=runpy.run_path("/tmp/codeaf-kubernetes-smoke.py")
# Pairing transcripts contain a temporary pairing code and comparison words.
# Keep the assertions while suppressing their evidence in this automation log.
scope=module["main"].__globals__
if sys.argv[1] in ("relay", "relay-after"):
    original=scope["check"]
    scope["check"]=lambda name,ok,evidence="": original(name,ok)
module["main"]()
' "$section"; then
    echo "PASS section $section"
  else
    echo "FAIL section $section" >&2
    return 1
  fi
}
run runner-0 control || bad=1
KUBE_CONTEXT="${KUBE_CONTEXT:-k3d-codeaf-org}" "$LOCAL_DIR/../scripts/operator-link.sh" | run codeaf-0 org || bad=1
run runner-0 job || bad=1
run codeaf-0 relay || bad=1
# Same relay on-disk checks as compose smoke.sh, without printing log lines or contents.
if k logs relay-0 | grep -q 'chat storage off' && \
   k exec relay-0 -- sh -c 'ls /data/relay/directory | grep -q "\.db$"; test "$(find /data/relay/blobs -type f 2>/dev/null | wc -l)" = 0'; then
  echo 'PASS relay persistence and no chat content'
else
  echo 'FAIL relay persistence or chat content' >&2; bad=1
fi
# A rollout replaces every pod; PVCs remain. Wait for every workload before checking again.
k rollout restart statefulset,deployment
for resource in $(k get statefulset,deployment -o name); do k rollout status "$resource" --timeout=900s; done
for pod in runner-0 codeaf-0; do k cp "$LOCAL_DIR/../../scripts/smoke.py" "$pod:/tmp/codeaf-kubernetes-smoke.py"; done
run runner-0 after || bad=1
run codeaf-0 after-org || bad=1
run codeaf-0 relay-after || bad=1
if [[ "$bad" == 0 ]]; then echo 'SMOKE PASSED'; else echo 'SMOKE FAILED' >&2; exit 1; fi

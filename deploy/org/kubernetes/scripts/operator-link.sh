#!/usr/bin/env bash
# Writes the one-time secret only to stdout for a private terminal or pipe.
set -euo pipefail
NAMESPACE=${NAMESPACE:-codeaf-org}
k() {
  if [[ -n "${KUBE_CONTEXT:-}" ]]; then
    kubectl --context "$KUBE_CONTEXT" -n "$NAMESPACE" "$@"
  else
    kubectl -n "$NAMESPACE" "$@"
  fi
}
link=$(k logs codeaf-0 | sed -n 's/.*\(codeaf:\/\/factory\/join?operator=true[^ ]*\).*/\1/p' | tail -1 | tr -d '\r')
[[ -n "$link" ]] || { echo 'No operator link: the organization may already be claimed.' >&2; exit 1; }
state=$(printf '{"verb":"check","link":"%s"}' "$link" | k exec -i codeaf-0 -- curl -sS -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8787/v1/factory-access | python3 -c 'import json,sys; print(json.load(sys.stdin).get("state","unknown"))')
[[ "$state" == ready ]] || { echo "Operator link unavailable ($state); sign in instead if already claimed." >&2; exit 1; }
printf '%s\n' "$link"

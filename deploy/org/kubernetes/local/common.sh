#!/usr/bin/env bash
# Shared targeting: scripts never fall back to the user's default kubeconfig.
LOCAL_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
export KUBECONFIG=${KUBECONFIG:-$LOCAL_DIR/.state/kubeconfig}
export NAMESPACE=${NAMESPACE:-codeaf-org}
# Every entry of a colon list is resolved (symlinks, .., ~), so no spelling of the default slips through.
if python3 - "$KUBECONFIG" <<'PY'
import os, sys
default = os.path.realpath(os.path.expanduser('~/.kube/config'))
entries = [e for e in sys.argv[1].split(os.pathsep) if e]
sys.exit(0 if any(os.path.realpath(os.path.expanduser(e)) == default for e in entries) else 1)
PY
then
  echo 'Refusing the user default kubeconfig; supply a dedicated KUBECONFIG.' >&2
  exit 2
fi
k() { kubectl --context "${KUBE_CONTEXT:-k3d-codeaf-org}" -n "$NAMESPACE" "$@"; }

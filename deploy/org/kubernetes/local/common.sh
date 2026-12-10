#!/usr/bin/env bash
# Shared targeting: scripts never fall back to the user's default kubeconfig.
LOCAL_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
export KUBECONFIG=${KUBECONFIG:-$LOCAL_DIR/.state/kubeconfig}
export NAMESPACE=${NAMESPACE:-codeaf-org}
if [[ "$KUBECONFIG" == "$HOME/.kube/config" ]]; then
  echo 'Refusing the user default kubeconfig; supply a dedicated KUBECONFIG.' >&2
  exit 2
fi
k() { kubectl --context "${KUBE_CONTEXT:-k3d-codeaf-org}" -n "$NAMESPACE" "$@"; }

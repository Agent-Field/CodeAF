#!/usr/bin/env bash
set -euo pipefail
source "$(dirname "$0")/common.sh"
umask 077
mkdir -p "$(dirname "$KUBECONFIG")"
if k3d cluster list -o json | python3 -c 'import json,sys; sys.exit(not any(c["name"]=="codeaf-org" for c in json.load(sys.stdin)))'; then
  # Reuse the existing cluster; write only the script-selected dedicated config.
  if [[ ! -f "$KUBECONFIG" ]]; then k3d kubeconfig get codeaf-org > "$KUBECONFIG"; fi
else
  k3d cluster create codeaf-org --servers 1 --agents 0 --no-lb --wait \
    --kubeconfig-update-default=false \
    --k3s-arg '--kubelet-arg=pod-max-pids=1024@server:0' \
    --k3s-arg '--disable=traefik@server:0' \
    -p '28787:30787@server:0:direct' -p '28788:30788@server:0:direct' \
    -p '28080:30080@server:0:direct'
  k3d kubeconfig get codeaf-org > "$KUBECONFIG"
fi
k get namespace "$NAMESPACE" >/dev/null 2>&1 || k create namespace "$NAMESPACE" >/dev/null
if ! k get secret codeaf-org >/dev/null 2>&1; then
  # Create the local Secret with generated keys only; never touch deploy/org/.env or read host provider keys.
  KUBE_CONTEXT="${KUBE_CONTEXT:-k3d-codeaf-org}" NAMESPACE="$NAMESPACE" SECRET_NAME=codeaf-org \
    OPENROUTER_API_KEY='' GH_TOKEN='' CODEAF_GITHUB_APP_PRIVATE_KEY='' \
    CODEAF_FACTORY_MODEL_KEY='' CODEAF_HOSTED_MODEL_KEY='' CODEAF_SMTP_URL='' \
    "$LOCAL_DIR/../scripts/create-secret.sh" >/dev/null
fi
printf 'Ready: cluster codeaf-org, namespace %s; dedicated kubeconfig %s\n' "$NAMESPACE" "$KUBECONFIG"

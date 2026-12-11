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
  # Run the original generator in a disposable private directory; do not create deploy/org/.env.
  scratch=$(mktemp -d)
  trap 'rm -rf "$scratch"' EXIT
  cp "$LOCAL_DIR/../../setup.sh" "$LOCAL_DIR/../../.env.example" "$scratch/"
  (cd "$scratch" && ./setup.sh >/dev/null)
  python3 - "$scratch/.env" "$NAMESPACE" <<'PY' | k create -f - >/dev/null
import base64,hashlib,json,sys
names = {'AGENTFIELD_API_KEY','CODEAF_FACTORY_TOKEN','CODEAF_HOSTED_SECRET','CODEAF_SERVER_KEY',
         'CODEAF_FACTORY_RUNNER_MODEL_TOKEN','CODEAF_FACTORY_SWEAF_MODEL_TOKEN','CODEAF_FACTORY_PRAF_MODEL_TOKEN'}
env = dict(line.rstrip('\n').split('=',1) for line in open(sys.argv[1]) if '=' in line and not line.startswith('#'))
data = {key:base64.b64encode(env[key].encode()).decode() for key in names}
# Derive the optional test git access without giving gitstub an organization access.
data['GITSTUB_TOKEN'] = base64.b64encode(hashlib.sha256(('gitstub:' + env['CODEAF_FACTORY_TOKEN']).encode()).hexdigest().encode()).decode()
print(json.dumps({'apiVersion':'v1','kind':'Secret','metadata':{'name':'codeaf-org','namespace':sys.argv[2]},'data':data}))
PY
fi
printf 'Ready: cluster codeaf-org, namespace %s; dedicated kubeconfig %s\n' "$NAMESPACE" "$KUBECONFIG"

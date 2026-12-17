#!/usr/bin/env bash
# Creates the organization Secret on any cluster without printing any value.
set -euo pipefail
umask 077

NAMESPACE=${NAMESPACE:-codeaf-org}
SECRET_NAME=${SECRET_NAME:-codeaf-org}
dry_run=0

for arg in "$@"; do
  case "$arg" in
    --dry-run) dry_run=1 ;;
    -h|--help)
      cat <<'USAGE'
Usage: create-secret.sh [--dry-run]

Creates the Kubernetes Secret expected by the codeaf organization Helm chart.
Refuses to replace an existing Secret and prints key names only, never values.

Environment:
  KUBE_CONTEXT   Optional kubectl context (default: current context)
  NAMESPACE      Target namespace (default: codeaf-org)
  SECRET_NAME    Target Secret name (default: codeaf-org)
  OPENROUTER_API_KEY, GH_TOKEN
                 Optional; prompted silently on a terminal when unset.
  CODEAF_GITHUB_APP_PRIVATE_KEY, CODEAF_FACTORY_MODEL_KEY,
  CODEAF_HOSTED_MODEL_KEY, CODEAF_SMTP_URL, CODEAF_AFI_SOURCE_KEY,
  CODEAF_AFI_GOOGLE_CLIENT_SECRET, CODEAF_AFI_SLACK_CLIENT_SECRET
                 Optional; included when set and non-empty.
USAGE
      exit 0
      ;;
    *)
      echo "Unknown option: $arg" >&2
      exit 2
      ;;
  esac
done

k() {
  if [[ -n "${KUBE_CONTEXT:-}" ]]; then
    kubectl --context "$KUBE_CONTEXT" -n "$NAMESPACE" "$@"
  else
    kubectl -n "$NAMESPACE" "$@"
  fi
}

if [[ "$dry_run" == 0 ]]; then
  if k get secret "$SECRET_NAME" >/dev/null 2>&1; then
    echo "Secret $SECRET_NAME already exists in namespace $NAMESPACE; refusing to replace it." >&2
    exit 1
  fi
  if [[ -z "${OPENROUTER_API_KEY+x}" && -t 0 ]]; then
    printf 'OPENROUTER_API_KEY (optional, Enter to skip): ' >&2
    IFS= read -rs OPENROUTER_API_KEY || true
    printf '\n' >&2
  fi
  if [[ -z "${GH_TOKEN+x}" && -t 0 ]]; then
    printf 'GH_TOKEN (optional, Enter to skip): ' >&2
    IFS= read -rs GH_TOKEN || true
    printf '\n' >&2
  fi
fi

export OPENROUTER_API_KEY="${OPENROUTER_API_KEY:-}"
export GH_TOKEN="${GH_TOKEN:-}"
export CODEAF_GITHUB_APP_PRIVATE_KEY="${CODEAF_GITHUB_APP_PRIVATE_KEY:-}"
export CODEAF_FACTORY_MODEL_KEY="${CODEAF_FACTORY_MODEL_KEY:-}"
export CODEAF_HOSTED_MODEL_KEY="${CODEAF_HOSTED_MODEL_KEY:-}"
export CODEAF_SMTP_URL="${CODEAF_SMTP_URL:-}"
export CODEAF_AFI_SOURCE_KEY="${CODEAF_AFI_SOURCE_KEY:-}"
export CODEAF_AFI_GOOGLE_CLIENT_SECRET="${CODEAF_AFI_GOOGLE_CLIENT_SECRET:-}"
export CODEAF_AFI_SLACK_CLIENT_SECRET="${CODEAF_AFI_SLACK_CLIENT_SECRET:-}"

generated_keys=(
  AGENTFIELD_API_KEY
  CODEAF_FACTORY_PRAF_MODEL_TOKEN
  CODEAF_FACTORY_RUNNER_MODEL_TOKEN
  CODEAF_FACTORY_SWEAF_MODEL_TOKEN
  CODEAF_FACTORY_TOKEN
  CODEAF_HOSTED_SECRET
  CODEAF_SERVER_KEY
  GITSTUB_TOKEN
)
optional_keys=(
  CODEAF_AFI_GOOGLE_CLIENT_SECRET
  CODEAF_AFI_SLACK_CLIENT_SECRET
  CODEAF_AFI_SOURCE_KEY
  CODEAF_FACTORY_MODEL_KEY
  CODEAF_GITHUB_APP_PRIVATE_KEY
  CODEAF_HOSTED_MODEL_KEY
  CODEAF_SMTP_URL
  GH_TOKEN
  OPENROUTER_API_KEY
)

selected_keys=("${generated_keys[@]}")
for key in "${optional_keys[@]}"; do
  if [[ -n "${!key:-}" ]]; then
    selected_keys+=("$key")
  fi
done

if [[ "$dry_run" == 1 ]]; then
  printf 'Dry run: would create Secret %s in namespace %s with keys:\n' "$SECRET_NAME" "$NAMESPACE"
  printf '%s\n' "${selected_keys[@]}" | LC_ALL=C sort | sed 's/^/  /'
  exit 0
fi

python3 - "$SECRET_NAME" "$NAMESPACE" <<'PY' | k create -f - >/dev/null
import base64, hashlib, json, os, secrets, sys

name, namespace = sys.argv[1], sys.argv[2]
raw = {
    'AGENTFIELD_API_KEY': secrets.token_hex(32),
    'CODEAF_FACTORY_TOKEN': secrets.token_hex(32),
    'CODEAF_HOSTED_SECRET': secrets.token_hex(32),
    'CODEAF_SERVER_KEY': secrets.token_hex(32),
    'CODEAF_FACTORY_RUNNER_MODEL_TOKEN': 'cfs_' + secrets.token_hex(32),
    'CODEAF_FACTORY_SWEAF_MODEL_TOKEN': 'cfs_' + secrets.token_hex(32),
    'CODEAF_FACTORY_PRAF_MODEL_TOKEN': 'cfs_' + secrets.token_hex(32),
}
# Derive the optional test git access without giving gitstub an organization access.
raw['GITSTUB_TOKEN'] = hashlib.sha256(('gitstub:' + raw['CODEAF_FACTORY_TOKEN']).encode()).hexdigest()

for key in (
    'OPENROUTER_API_KEY',
    'GH_TOKEN',
    'CODEAF_GITHUB_APP_PRIVATE_KEY',
    'CODEAF_FACTORY_MODEL_KEY',
    'CODEAF_HOSTED_MODEL_KEY',
    'CODEAF_SMTP_URL',
    'CODEAF_AFI_SOURCE_KEY',
    'CODEAF_AFI_GOOGLE_CLIENT_SECRET',
    'CODEAF_AFI_SLACK_CLIENT_SECRET',
):
    val = os.environ.get(key, '')
    if val:
        raw[key] = val

data = {k: base64.b64encode(v.encode()).decode() for k, v in raw.items()}
print(json.dumps({
    'apiVersion': 'v1',
    'kind': 'Secret',
    'type': 'Opaque',
    'metadata': {'name': name, 'namespace': namespace},
    'data': data,
}))
PY

printf 'Created Secret %s in namespace %s with keys:\n' "$SECRET_NAME" "$NAMESPACE"
printf '%s\n' "${selected_keys[@]}" | LC_ALL=C sort | sed 's/^/  /'

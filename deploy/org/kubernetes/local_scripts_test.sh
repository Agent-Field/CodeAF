#!/usr/bin/env bash
# A failed org check runs in a pipeline: its exit must still make the entire smoke fail.
set -euo pipefail
cd "$(dirname "$0")"
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
cat > "$scratch/kubectl" <<'STUB'
#!/usr/bin/env bash
set -eu
while [[ "$1" != get && "$1" != cp && "$1" != logs && "$1" != exec && "$1" != rollout ]]; do shift; done
case "$1 $2" in
  'get deployment') printf 1 ;;
  'get statefulset,deployment') echo statefulset/codeaf ;;
  'logs codeaf-0') echo 'codeaf://factory/join?operator=true&test=fake' ;;
  'logs relay-0') echo 'chat storage off' ;;
  'exec -i')
    case "$*" in
      *--data-binary*) cat >/dev/null; echo '{"state":"ready"}' ;;
      *) if [[ "${*: -1}" == org ]]; then cat >/dev/null; [[ "${FAIL_ORG:-0}" != 1 ]]; fi ;;
    esac ;;
esac
STUB
chmod +x "$scratch/kubectl"
for fail in 0 1; do
  rc=0
  PATH="$scratch:$PATH" KUBECONFIG="$scratch/kubeconfig" FAIL_ORG=$fail ./local/smoke.sh > "$scratch/output" 2>&1 || rc=$?
  if [[ "$rc" != "$fail" ]]; then cat "$scratch/output"; echo 'FAIL smoke exit propagation'; exit 1; fi
done
echo 'PASS smoke: org pipeline failures propagate and successful sections leave the stack running'

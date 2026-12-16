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

# Test scripts/create-secret.sh offline with a stub kubectl.
secret_dir="$scratch/secret-test"
mkdir -p "$secret_dir"
cat > "$secret_dir/kubectl" <<'STUB'
#!/usr/bin/env bash
set -eu
echo "$*" >> "$STUB_LOG"
while [[ "$1" != get && "$1" != create ]]; do shift; done
case "$1 $2" in
  'get secret')
    [[ -f "$STUB_SECRET" ]] ;;
  'create -f')
    cat > "$STUB_SECRET" ;;
  *)
    echo "unexpected kubectl call: $*" >&2
    exit 99 ;;
esac
STUB
chmod +x "$secret_dir/kubectl"

# 1. --dry-run prints key names without contacting kubectl.
dry_log="$scratch/dry.log"
dry_out=$(PATH="$secret_dir:$PATH" STUB_LOG="$dry_log" STUB_SECRET="$scratch/none.json" \
  OPENROUTER_API_KEY='sk-or-secret-marker' GH_TOKEN='' \
  ./scripts/create-secret.sh --dry-run 2>&1)
if [[ -f "$dry_log" ]]; then echo 'FAIL create-secret --dry-run contacted kubectl'; exit 1; fi
if grep -q 'sk-or-secret-marker' <<<"$dry_out"; then echo 'FAIL create-secret --dry-run printed a secret value'; exit 1; fi
for key in AGENTFIELD_API_KEY CODEAF_FACTORY_TOKEN CODEAF_HOSTED_SECRET CODEAF_SERVER_KEY \
           CODEAF_FACTORY_RUNNER_MODEL_TOKEN CODEAF_FACTORY_SWEAF_MODEL_TOKEN CODEAF_FACTORY_PRAF_MODEL_TOKEN \
           GITSTUB_TOKEN OPENROUTER_API_KEY; do
  grep -qx "  $key" <<<"$dry_out" || { echo "FAIL create-secret --dry-run missing $key"; exit 1; }
done

# 2. Creating a Secret writes expected key names and formats, never prints values.
secret_json="$scratch/created-secret.json"
create_log="$scratch/create.log"
create_out=$(PATH="$secret_dir:$PATH" STUB_LOG="$create_log" STUB_SECRET="$secret_json" \
  KUBE_CONTEXT=demo-ctx NAMESPACE=custom-ns SECRET_NAME=my-org \
  OPENROUTER_API_KEY='sk-or-never-print-this' GH_TOKEN='ghp-never-print-this' \
  ./scripts/create-secret.sh 2>&1)
python3 - "$secret_json" "$create_out" <<'PY'
import base64, hashlib, json, re, sys
doc = json.loads(open(sys.argv[1]).read())
out = sys.argv[2]
assert doc['kind'] == 'Secret'
assert doc['metadata'] == {'name': 'my-org', 'namespace': 'custom-ns'}, doc['metadata']
raw = {k: base64.b64decode(v).decode() for k, v in doc['data'].items()}
expected = {
    'AGENTFIELD_API_KEY', 'CODEAF_FACTORY_TOKEN', 'CODEAF_HOSTED_SECRET', 'CODEAF_SERVER_KEY',
    'CODEAF_FACTORY_RUNNER_MODEL_TOKEN', 'CODEAF_FACTORY_SWEAF_MODEL_TOKEN', 'CODEAF_FACTORY_PRAF_MODEL_TOKEN',
    'GITSTUB_TOKEN', 'OPENROUTER_API_KEY', 'GH_TOKEN',
}
assert set(raw.keys()) == expected, set(raw.keys()) ^ expected
hex64 = re.compile(r'^[0-9a-f]{64}$')
cfs64 = re.compile(r'^cfs_[0-9a-f]{64}$')
for k in ('AGENTFIELD_API_KEY', 'CODEAF_FACTORY_TOKEN', 'CODEAF_HOSTED_SECRET', 'CODEAF_SERVER_KEY', 'GITSTUB_TOKEN'):
    assert hex64.match(raw[k]), (k, len(raw[k]))
for k in ('CODEAF_FACTORY_RUNNER_MODEL_TOKEN', 'CODEAF_FACTORY_SWEAF_MODEL_TOKEN', 'CODEAF_FACTORY_PRAF_MODEL_TOKEN'):
    assert cfs64.match(raw[k]), (k, len(raw[k]))
assert raw['GITSTUB_TOKEN'] == hashlib.sha256(('gitstub:' + raw['CODEAF_FACTORY_TOKEN']).encode()).hexdigest()
assert raw['OPENROUTER_API_KEY'] == 'sk-or-never-print-this'
assert raw['GH_TOKEN'] == 'ghp-never-print-this'
for k, v in raw.items():
    assert k in out, f'missing key name {k} in output'
    assert v not in out, f'leaked secret value for {k}'
PY
grep -q -- '--context demo-ctx -n custom-ns create -f -' "$create_log" || { echo 'FAIL create-secret context/namespace args'; exit 1; }

# 3. Refuses to replace an existing Secret.
rc=0
exists_out=$(PATH="$secret_dir:$PATH" STUB_LOG="$create_log" STUB_SECRET="$secret_json" \
  NAMESPACE=custom-ns SECRET_NAME=my-org OPENROUTER_API_KEY='' GH_TOKEN='' \
  ./scripts/create-secret.sh 2>&1) || rc=$?
if [[ "$rc" == 0 ]]; then echo 'FAIL create-secret overwrote existing Secret'; exit 1; fi
grep -qi 'already exists' <<<"$exists_out" || { echo "FAIL unexpected message: $exists_out"; exit 1; }

echo 'PASS create-secret: dry-run, key formats, GITSTUB_TOKEN derivation, refusal on existing Secret and no value leaks'

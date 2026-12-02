#!/usr/bin/env bash
# Check the precise Azure CLI calls and dry-run behavior without an account.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export MKT_AZ_LOG=$work/az.jsonl
export PATH="$work:$PATH"
cat >"$work/az" <<'MOCK'
#!/usr/bin/env python3
"""Record the Azure request and return only local fixture responses."""
import json
import os
import sys

args = sys.argv[1:]
with open(os.environ["MKT_AZ_LOG"], "a") as log:
    log.write(json.dumps(args) + "\n")
if args[:3] == ["ad", "sp", "list"]:
    number = 1 if args[4] == "Microsoft Partner Center Resource Provider" else 2
    print(f"00000000-0000-0000-0000-00000000000{number}")
elif args[:3] == ["sig", "image-version", "show"]:
    print('{"id":"/fixtures/gallery/image/versions/2.4.6","replicationState":"Completed"}')
elif args[:3] == ["role", "assignment", "list"] and os.environ.get("MKT_AZ_EXISTING"):
    print("/fixtures/role-assignment")
elif args[:3] == ["sig", "image-version", "list"] and os.environ.get("MKT_AZ_EXISTING"):
    print("/fixtures/gallery/image/versions/2.4.6")
MOCK
chmod +x "$work/az"
args=(--subscription 00000000-0000-0000-0000-000000000123 --resource-group fixture-group
  --location westus2 --gallery fixture.gallery --image fixture-image --publisher fixture-publisher
  --offer fixture-offer --sku fixture-sku --version 2.4.6)
vhd=(--vhd-url https://fixtureblob.blob.core.windows.net/os/codeaf.vhd --storage-account fixtureblob)
for verb in init from-vhd show share-with-partner-center; do
  "$here/publish-image.sh" "$verb" "${args[@]}" "${vhd[@]}" >"$work/$verb.output"
done
MKT_AZ_EXISTING=1 "$here/publish-image.sh" from-vhd "${args[@]}" "${vhd[@]}"
MKT_AZ_EXISTING=1 "$here/publish-image.sh" share-with-partner-center "${args[@]}"
for verb in init from-vhd show share-with-partner-center; do
  "$here/publish-image.sh" --dry-run "$verb" "${args[@]}" "${vhd[@]}" >"$work/$verb.dry"
done
python3 - "$work" <<'PY'
import json
from pathlib import Path
import shlex
import sys

work = Path(sys.argv[1])
sub = "00000000-0000-0000-0000-000000000123"
group = "fixture-group"
location = "westus2"
gallery = ["--resource-group", group, "--gallery-name", "fixture.gallery"]
image = [*gallery, "--gallery-image-definition", "fixture-image"]
version = [*image, "--gallery-image-version", "2.4.6"]
scope = f"/subscriptions/{sub}/resourceGroups/{group}/providers/Microsoft.Compute/galleries/fixture.gallery"
base = ["--subscription", sub, "--only-show-errors"]
role = "Compute Gallery Image Reader"
none = ["--output", "none"]
expected = {
    "init": [
        ["group", "create", "--name", group, "--location", location, *none],
        ["sig", "create", *gallery, "--location", location, *none],
        ["sig", "image-definition", "create", *image, "--location", location, "--publisher", "fixture-publisher",
         "--offer", "fixture-offer", "--sku", "fixture-sku", "--os-type", "Linux", "--os-state", "Generalized",
         "--hyper-v-generation", "V2", "--features", "SecurityType=TrustedLaunchSupported", *none],
    ],
    "from-vhd": [
        ["sig", "image-version", "list", *image, "--query", "[?name=='2.4.6'].id", "--output", "tsv"],
        ["sig", "image-version", "create", *version, "--location", location, "--target-regions", location,
         "--os-vhd-uri", "https://fixtureblob.blob.core.windows.net/os/codeaf.vhd",
         "--os-vhd-storage-account", "fixtureblob", *none],
    ],
    "show": [
        ["sig", "image-version", "show", *version, "--expand", "ReplicationStatus",
         "--query", "{id:id,replicationState:replicationStatus.aggregatedState}", "--output", "json"],
    ],
    "share-with-partner-center": [
        ["provider", "register", "--namespace", "Microsoft.PartnerCenterIngestion", "--wait", *none],
    ],
}
share = expected["share-with-partner-center"]
already_shared = share.copy()
for number, name in enumerate(("Microsoft Partner Center Resource Provider", "Compute Image Registry"), 1):
    principal = f"00000000-0000-0000-0000-00000000000{number}"
    read = [
        ["ad", "sp", "list", "--display-name", name, "--query", f"[?displayName=='{name}'].id", "--output", "tsv"],
        ["role", "assignment", "list", "--assignee-object-id", principal, "--scope", scope, "--role", role, "--fill-principal-name", "false",
         "--query", "[].id", "--output", "tsv"],
    ]
    share.extend(read)
    already_shared.extend(read)
    share.append(["role", "assignment", "create", "--assignee-object-id", principal,
                  "--assignee-principal-type", "ServicePrincipal", "--scope", scope, "--role", role, *none])
calls = [json.loads(line) for line in (work / "az.jsonl").read_text().splitlines()]
plain = [command + base for commands in expected.values() for command in commands]
if calls != plain + [expected["from-vhd"][0] + base] + [command + base for command in already_shared]:
    raise SystemExit("The actual Azure CLI calls differed from the expected scoped calls.")
assert json.loads((work / "show.output").read_text()) == {
    "id": "/fixtures/gallery/image/versions/2.4.6", "replicationState": "Completed"
}
for verb, commands in expected.items():
    projected = [shlex.split(line) for line in (work / f"{verb}.dry").read_text().splitlines()]
    assert projected == [["az", *command, *base] for command in commands], verb
    print(f"PASS azure-{verb} Exact mocked commands and dry-run output.")
print("PASS azure-idempotent Existing image versions and Partner Center assignments were retained.")
PY

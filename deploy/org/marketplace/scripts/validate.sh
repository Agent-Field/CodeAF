#!/usr/bin/env bash
# Run every marketplace pull request check on a machine without credentials.
set -euo pipefail
market=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$market"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0

run_check() {
  local id=$1 text=$2
  shift 2
  if "$@"; then
    printf 'PASS %s %s\n' "$id" "$text"
  else
    printf 'FAIL %s %s\n' "$id" "$text"
    failed=1
  fi
}

# The validation runner invokes this callback by name.
# shellcheck disable=SC2329
packer_cmd() {
  (cd packer && packer "$@")
}

# The validation runner invokes this callback by name.
# shellcheck disable=SC2329
terraform_prepare() {
  mkdir -p "$work/terraform" || return
  cp gcp/terraform/*.tf gcp/terraform/marketplace_test.tfvars "$work/terraform/" || return
  TF_DATA_DIR="$work/terraform-data" terraform -chdir="$work/terraform" init -backend=false -input=false -no-color
}

# The validation runner invokes this callback by name.
# shellcheck disable=SC2329
terraform_check() {
  TF_DATA_DIR="$work/terraform-data" terraform -chdir="$work/terraform" validate -no-color
}

# The validation runner invokes this callback by name.
# shellcheck disable=SC2329
metadata_keys() {
  python3 -B - <<'PY'
import ast
from pathlib import Path
import re
import sys

config = ast.parse(Path("image/usr/local/lib/codeaf/config.py").read_text())
fields = next(ast.literal_eval(statement.value) for statement in config.body
              if isinstance(statement, ast.Assign) and any(
                  isinstance(target, ast.Name) and target.id == "FIELDS" for target in statement.targets))
expected = {attribute: field for field, (attribute, _) in fields.items()}
terraform = Path("gcp/terraform")
main = (terraform / "main.tf").read_text()
blocks = re.findall(r'(?ms)^( +)metadata\s*=\s*\{(.*?)^\1\}', main)
if len(blocks) != 1:
    sys.exit("Expected a single instance metadata map.")
lines = [line.strip() for line in blocks[0][1].splitlines() if line.strip()]
matches = [re.fullmatch(r'"([^"]+)"\s*=\s*var\.([a-z0-9_]+)', line) for line in lines]
if not all(matches):
    sys.exit("Every Terraform metadata entry must bind a literal name to a variable.")
actual = dict(match.groups() for match in matches)
if len(actual) != len(lines):
    sys.exit("Terraform declares a duplicate metadata key.")
if actual != expected:
    print("Unexpected or mismatched Terraform settings:", sorted(actual.items() - expected.items()), file=sys.stderr)
    print("Missing first-boot settings:", sorted(expected.items() - actual.items()), file=sys.stderr)
    sys.exit(1)
variables = set(re.findall(r'^variable\s+"([^"]+)"', (terraform / "variables.tf").read_text(), re.M))
if not set(actual.values()) <= variables:
    sys.exit("Terraform references undeclared first-boot variables.")
print("The Google attribute map agrees in both directions:", ", ".join(sorted(actual)))
aws = Path("aws/codeaf-ami.cfn.yaml").read_text().partition("            codeaf:\n")[2]
aws_fields = re.findall(r'^ {14}([a-z_]+): ', aws, re.M)
if len(aws_fields) != len(fields) or set(aws_fields) != fields.keys():
    sys.exit("CloudFormation user data does not carry the same codeaf settings.")
PY
}

shell_files=()
while IFS= read -r -d '' file; do
  IFS= read -r first_line <"$file" || continue
  if [[ $first_line == '#!'*bash || $first_line == '#!'*/sh ]]; then
    shell_files+=("$file")
  fi
done < <(find . -type f -print0)

# The validation runner invokes this callback by name.
# shellcheck disable=SC2329
shell_syntax() {
  local file
  for file in "${shell_files[@]}"; do
    bash -n "$file" || return
  done
}

run_check packer-format 'Packer files are formatted.' packer_cmd fmt -check -recursive .
run_check packer-init 'Packer plugins initialized.' packer_cmd init .
run_check packer-validate 'All four Packer sources validated.' packer_cmd validate -var-file=placeholder.pkrvars.hcl .
run_check cloudformation 'CloudFormation passed without warnings.' cfn-lint --non-zero-exit-code warning -t aws/codeaf-ami.cfn.yaml
run_check terraform-format 'Terraform files are formatted.' terraform -chdir=gcp/terraform fmt -check -recursive
run_check terraform-init 'The Google provider initialized without a backend.' terraform_prepare
run_check terraform-validate 'Terraform provider and module schemas validated.' terraform_check
run_check metadata-keys 'CloudFormation and Terraform match the first-boot settings.' metadata_keys
run_check shell-syntax 'All Bash scripts parsed.' shell_syntax
run_check shellcheck 'All marketplace shell scripts passed ShellCheck.' shellcheck -x "${shell_files[@]}"
run_check policy-fixtures 'The policy fixture passed every isolated violation.' scripts/policy-check-test.sh
run_check azure-fixtures 'The Azure publisher passed the CLI mock checks.' azure/publish-image-test.sh
exit "$failed"

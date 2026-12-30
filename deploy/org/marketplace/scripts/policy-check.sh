#!/usr/bin/env bash
# Check a pristine guest before publication or after extracting its disk.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
exec python3 -B "$here/policy-check.py" "$@"

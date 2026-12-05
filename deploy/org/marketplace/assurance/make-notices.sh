#!/usr/bin/env bash
# Assemble package attribution and fetch complete texts from a pinned SPDX release.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
exec python3 -B "$here/make-notices.py" "$@"

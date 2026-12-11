#!/usr/bin/env bash
# Offline contract checks; rendering starts no containers and needs no credentials.
set -euo pipefail
cd "$(dirname "$0")"
if ! command -v helm >/dev/null; then echo 'SKIP chart: helm is missing'; exit 0; fi
python3 tests.py

#!/usr/bin/env python3
"""Build attribution and license files from the SPDX JSON created by Syft."""

import argparse
import json
from pathlib import Path
import re
import shutil
import subprocess

SPDX_RELEASE = "v3.26.0"
DATA = f"https://raw.githubusercontent.com/spdx/license-list-data/{SPDX_RELEASE}"


def fetch(path):
    return subprocess.check_output(["curl", "-fsSL", "--retry", "2", "--max-time", "30", f"{DATA}/{path}"])


def cell(value):
    return str(value).replace("|", "\\|").replace("\n", " ").replace("\r", " ")


def collect_license_ids(value):
    if isinstance(value, dict):
        for key, item in value.items():
            if key in {"dataLicense", "licenseDeclared", "licenseConcluded", "licenseInfoFromFiles", "licenseInfoInFiles"}:
                fields = item if isinstance(item, list) else [item]
                for field in fields:
                    yield from re.findall(r"[A-Za-z0-9][A-Za-z0-9.\-]*\+?", field)
            else:
                yield from collect_license_ids(item)
    elif isinstance(value, list):
        for item in value:
            yield from collect_license_ids(item)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sbom_dir", type=Path)
    parser.add_argument("output_dir", type=Path)
    parser.add_argument("codeaf_license", type=Path)
    args = parser.parse_args()
    components = set()
    wanted = set()
    for path in sorted(args.sbom_dir.glob("*.spdx.json")):
        doc = json.loads(path.read_text())
        wanted.update(collect_license_ids(doc))
        for package in doc.get("packages", []):
            declared = package.get("licenseDeclared", "NOASSERTION")
            concluded = package.get("licenseConcluded", "NOASSERTION")
            expression = next((item for item in (concluded, declared) if item not in {"NONE", "NOASSERTION"}), declared)
            components.add((package["name"], package.get("versionInfo", ""), expression))
        for entry in doc.get("hasExtractedLicensingInfos", []):
            name = entry.get("licenseId", "")
            body = entry.get("extractedText", "")
            if re.fullmatch(r"LicenseRef-[A-Za-z0-9.\-]+", name) and body and body != "NOASSERTION":
                destination = args.output_dir / "licenses"
                destination.mkdir(parents=True, exist_ok=True)
                (destination / f"{name}.txt").write_text(body + "\n")
    if not components:
        parser.error("No SPDX packages were found.")
    licenses = {item["licenseId"] for item in json.loads(fetch("json/licenses.json"))["licenses"]}
    exceptions = {item["licenseExceptionId"] for item in json.loads(fetch("json/exceptions.json"))["exceptions"]}
    wanted = {token.rstrip("+") for token in wanted} | {"Apache-2.0"}
    destination = args.output_dir / "licenses"
    destination.mkdir(parents=True, exist_ok=True)
    for name in sorted(wanted & (licenses | exceptions)):
        directory = "text" if name in licenses else "exceptions"
        target = destination / f"{name}.txt"
        if not target.is_file():
            target.write_bytes(fetch(f"{directory}/{name}.txt"))
    shutil.copyfile(args.codeaf_license, destination / "codeaf-LICENSE.txt")
    with (args.output_dir / "THIRD_PARTY_NOTICES.md").open("w") as out:
        out.write("# Third-party notices for codeaf\n\n")
        out.write(f"SPDX license texts come from license-list-data {SPDX_RELEASE}. "
                  "Component and license information comes from the accompanying SPDX JSON files.\n\n")
        out.write("## Source code\n\n")
        out.write("Source for GPL, LGPL and other copyleft distribution packages is available from the "
                  "[Ubuntu archive](https://archive.ubuntu.com/ubuntu/pool/) and the "
                  "[Debian archive](https://deb.debian.org/debian/pool/). "
                  "Use the corresponding package and version below. "
                  "The application sources are available from the "
                  "[codeaf](https://github.com/Agent-Field/codeaf), "
                  "[AgentField](https://github.com/Agent-Field/agentfield), "
                  "[SWE-AF](https://github.com/Agent-Field/SWE-AF), "
                  "[pr-af](https://github.com/Agent-Field/pr-af), and "
                  "[Caddy](https://github.com/caddyserver/caddy) repositories. "
                  "Package URLs and SBOM external references identify other upstream sources.\n\n")
        out.write("| Component | Version | SPDX license |\n| --- | --- | --- |\n")
        for component in sorted(components):
            out.write("| " + " | ".join(map(cell, component)) + " |\n")
    print(f"PASS notices Recorded {len(components)} component and version entries with {len(wanted & (licenses | exceptions))} SPDX texts.")


if __name__ == "__main__":
    main()

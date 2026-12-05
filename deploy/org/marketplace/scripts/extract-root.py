#!/usr/bin/env python3
"""Extract policy or catalog files from an ext4 guest using debugfs."""

import argparse
from pathlib import Path
import re
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("device")
    parser.add_argument("output", type=Path)
    parser.add_argument("scope", choices=["policy", "assurance"])
    args = parser.parse_args()
    root = args.output.resolve()

    def debug(command):
        return subprocess.run(["debugfs", "-R", command, args.device], check=True,
                              capture_output=True, text=True).stdout

    def dump(source):
        if not debug(f"stat {source}").startswith("Inode:"):
            return
        destination = root / source.lstrip("/")
        destination.parent.mkdir(parents=True, exist_ok=True)
        debug(f"rdump {source} {destination.parent}")
        if not destination.exists() and not destination.is_symlink():
            raise RuntimeError(f"debugfs did not extract {source}")

    if args.scope == "assurance":
        # Materialize the release identity because /etc/os-release is a guest-relative symlink.
        release = debug("cat /usr/lib/os-release")
        if not re.search(r"(?m)^ID=", release):
            release = debug("cat /etc/os-release")
        if not re.search(r"(?m)^ID=", release):
            raise RuntimeError("Could not read the guest OS release identity.")
        identity = root / "etc/os-release"
        identity.parent.mkdir(parents=True, exist_ok=True)
        identity.write_text(release)
        # Trivy identifies Ubuntu using the distribution fields in lsb-release.
        paths = ("/etc/lsb-release", "/var/lib/dpkg", "/usr/local", "/opt")
    else:
        paths = ("/etc", "/root", "/home", "/opt", "/usr/local", "/var/lib/cloud", "/var/lib/dpkg/status",
                 "/var/lib/dbus/machine-id", "/var/log", "/var/lib/waagent", "/usr/sbin/waagent",
                 "/usr/bin/waagent", "/var/lib/codeaf", "/var/lib/docker/image",
                 "/var/lib/docker/containers", "/var/lib/docker/volumes")
        # OCI configuration and manifest blobs are small. Avoid dumping compressed image layers.
        for containerd in ("/var/lib/containerd", "/var/lib/docker/containerd/daemon"):
            store = f"{containerd}/io.containerd.content.v1.content/blobs/sha256"
            for line in debug(f"ls -l {store}").splitlines():
                columns = line.split()
                if len(columns) >= 9 and re.fullmatch(r"[a-f0-9]{64}", columns[-1]) and columns[5].isdigit():
                    if 0 < int(columns[5]) <= 1024 * 1024:
                        dump(f"{store}/{columns[-1]}")
    for path in paths:
        dump(path)


if __name__ == "__main__":
    main()

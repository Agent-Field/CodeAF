#!/usr/bin/env python3
"""Check publication policy against the live root or an extracted guest."""

import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import stat


here = Path(__file__).resolve().parent
gate_path = next(path for path in (here / "image-gate.py", here / "../../gate/image-gate.py") if path.is_file())
spec = importlib.util.spec_from_file_location("org_image_gate", gate_path)
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)


def regular(path):
    return stat.S_ISREG(path.lstat().st_mode) if os.path.lexists(path) else False


def read(path):
    return path.read_text(errors="replace") if regular(path) else ""


def present(path):
    return os.path.lexists(path)


def files(root, relative):
    for directory, dirs, names in os.walk(root / relative, followlinks=False):
        if Path(directory) == root:
            dirs[:] = [name for name in dirs if name not in {"proc", "sys", "dev", "run"}]
        for name in names:
            yield Path(directory) / name


def ssh_directives(root, path, active=()):
    if path in active:
        raise ValueError("cyclic sshd Include")
    if path.is_symlink():
        target = path.readlink()
        child = root / target.relative_to("/") if target.is_absolute() else path.parent / target
        child = Path(os.path.normpath(child))
        if not child.is_relative_to(root):
            raise ValueError("sshd Include leaves the image root")
        yield from ssh_directives(root, child, (*active, path))
        return
    for line in read(path).splitlines():
        tokens = shlex.split(re.sub(r"^(\s*\w+)\s*=\s*", r"\1 ", line), comments=True)
        if len(tokens) < 2:
            continue
        key, *values = tokens
        if key.lower() == "include":
            for value in values:
                pattern = value.lstrip("/") if value.startswith("/") else "etc/ssh/" + value
                for include in sorted(root.glob(pattern)):
                    yield from ssh_directives(root, include, (*active, path))
        else:
            name = key.lower()
            if name == "challengeresponseauthentication":
                name = "kbdinteractiveauthentication"
            yield name, values


def assignments(value):
    try:
        return (word.partition("=") for word in shlex.split(value, comments=True))
    except ValueError:
        return (value.strip().partition("="),)


def secret_value(name, value):
    value = value.strip().strip("\"'")
    harmless = not value or value.lower() in gate.BENIGN_VALUES or value.startswith(("/", "./"))
    harmless |= re.fullmatch(r"\d+(?:\.\d+)*", value) is not None
    return gate.secret_name(name) and not harmless or any(rx.search(value.encode()) for _, rx in gate.KEY_RES)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path("/"))
    parser.add_argument("--cloud", choices=["none", "aws", "azure", "gcp"], default="none")
    parser.add_argument("--ami-json", type=Path)
    parser.add_argument("--template", type=Path)
    parser.add_argument("--docs-dir", type=Path)
    args = parser.parse_args()
    root = args.root.resolve()
    failures = 0

    def check(identifier, ok, description):
        nonlocal failures
        print(f"{'PASS' if ok else 'FAIL'} {identifier} {description}")
        failures += not ok

    accounts = [line.split(":") for line in read(root / "etc/passwd").splitlines() if line.count(":") >= 6]
    try:
        directives = list(ssh_directives(root, root / "etc/ssh/sshd_config"))
        ssh_readable = True
    except (ValueError, OSError):
        directives = []
        ssh_readable = False
    globals_ = {}
    conditional = {}
    settings = globals_
    additional_keys = []
    for name, values in directives:
        if name == "match":
            settings = {}
            conditional.setdefault("blocks", []).append(settings)
        else:
            settings.setdefault(name, values[0].lower())
        if name == "authorizedkeysfile":
            additional_keys.extend(item for item in values if item.lower() != "none")

    key_files = [path for path in files(root, ".") if path.name in {"authorized_keys", "authorized_keys2"}]
    for user, _, uid, _, _, home, *_ in accounts:
        for pattern in additional_keys:
            template = pattern if pattern.startswith("/") else home + "/" + pattern
            fields = {"h": home, "u": user, "U": uid, "%": "%"}
            target = re.sub(r"%(h|u|U|%)", lambda match: fields[match[1]], template)
            if present(root / target.lstrip("/")):
                key_files.append(root / target.lstrip("/"))
    check("authorized-keys", ssh_readable and not key_files, "No installed SSH authorization files.")
    check("host-keys", not list((root / "etc/ssh").glob("ssh_host_*")), "No installed SSH host keys.")
    secure = {
        "passwordauthentication": {"no"},
        "kbdinteractiveauthentication": {"no"},
        "permitrootlogin": {"no", "prohibit-password", "without-password", "forced-commands-only"},
    }
    check("sshd-auth", ssh_readable and all(
        globals_.get(setting) in accepted
        and all(block.get(setting, "no") in accepted for block in conditional.get("blocks", []))
        for setting, accepted in secure.items()
    ), "Effective sshd settings prohibit password and keyboard-interactive login.")

    shadow = [line.split(":")[:2] for line in read(root / "etc/shadow").splitlines() if ":" in line]
    check("root-locked", any(name == "root" and value.startswith(("!", "*")) for name, value in shadow), "Root is locked.")
    check("password-hashes", bool(shadow) and all(value.startswith(("!", "*")) for _, value in shadow), "All password hashes are locked.")

    history_names = {".bash_history", ".zsh_history", ".sh_history", ".ash_history", ".history",
                     ".python_history", ".lesshst", ".viminfo", ".node_repl_history", ".sqlite_history"}
    histories = (path for tree in ("root", "home") for path in files(root, tree) if path.name in history_names)
    check("history", not any(regular(path) and path.stat().st_size for path in histories), "Shell and tool histories are empty.")
    cloud = root / "var/lib/cloud"
    check("cloud-init", not present(cloud / "instance")
          and not list((cloud / "instances").glob("*"))
          and not list((cloud / "data").glob("*"))
          and not any(path.stat().st_size for path in (root / "var/log").glob("cloud-init*.log*") if regular(path)),
          "Cloud-init state and logs are empty.")
    mid = root / "etc/machine-id"
    dbus = root / "var/lib/dbus/machine-id"
    check("machine-id", regular(mid) and mid.stat().st_size == 0 and (not present(dbus) or dbus.is_symlink()), "Machine ID is empty.")

    scanned_trees = ("etc", "root", "home", "opt", "usr/local", "var/lib/cloud", "var/log")
    secret_files = []
    bad_env = []
    for tree in scanned_trees:
        for path in files(root, tree):
            if not regular(path):
                continue
            relative = path.relative_to(root).as_posix()
            content = path.read_bytes()
            if any(rx.search(content) for _, rx in gate.KEY_RES):
                secret_files.append(relative)
            if relative == "etc/environment" or relative.startswith("etc/default/"):
                env_lines = (line.strip().removeprefix("export ") for line in content.decode(errors="replace").splitlines())
            elif relative.startswith("etc/profile.d/"):
                # A shell script can have temporary variables named key. Only exported
                # declarations enter the environment. The content scan covers all lines.
                env_lines = (line.strip().removeprefix("export ") for line in content.decode(errors="replace").splitlines()
                             if line.strip().startswith("export "))
            elif "/systemd/" in relative:
                env_lines = (line.strip().partition("=")[2] for line in content.decode(errors="replace").splitlines()
                             if re.match(r"^\s*Environment\s*=", line))
            else:
                continue
            for line in env_lines:
                for name, separator, value in assignments(line):
                    if separator and re.fullmatch(r"\w+", name) and secret_value(name, value):
                        bad_env.append(f"{relative} ({name})")
    check("secret-shapes", not secret_files, "Secret shapes absent." if not secret_files else f"Secret shapes in {', '.join(secret_files)}.")
    check("host-env", not bad_env, "No secret values in host environment declarations."
          if not bad_env else f"Secret-looking declarations in {', '.join(sorted(set(bad_env)))}.")

    docker = root / "var/lib/docker"
    bad_image_env = False
    inspected_configs = set()
    configs = list(docker.glob("image/*/imagedb/content/sha256/*"))
    # Docker's containerd image store may be external or embedded.
    for store in (root / "var/lib/containerd", docker / "containerd/daemon"):
        configs.extend(store.glob("io.containerd.content.v1.content/blobs/sha256/*"))
    for path in configs:
        if not regular(path):
            continue
        with path.open("rb") as contents:
            if contents.read(1) != b"{":
                continue
        try:
            document = json.loads(path.read_bytes())
            config = document.get("config", {})
            env = config.get("Env") or []
            if "rootfs" in document or "Env" in config:
                inspected_configs.add(path.name)
            bad_image_env |= any(secret_value(*entry.split("=", 1)) for entry in env if "=" in entry)
        except (ValueError, AttributeError, TypeError):
            bad_image_env = True
    locked = re.findall(r"(?m)^[A-Z_]+=[^\n]*@sha256:[a-f0-9]{64}$", read(root / "opt/codeaf/images.lock.env"))
    enough_configs = len(inspected_configs) >= len(locked)
    check("image-env", not bad_image_env and enough_configs,
          f"No secret values in {len(inspected_configs)} baked container environment declarations."
          if not bad_image_env and enough_configs else "Baked image configurations were missing or included secret values.")
    check("stack-state", not any(present(root / path) for path in ("opt/codeaf/.env", "var/lib/codeaf/firstboot.done"))
          and not list((docker / "containers").glob("*"))
          and not any(any(volume.iterdir()) for volume in docker.glob("volumes/*/_data") if volume.is_dir()),
          "The stack has no runtime state.")

    user_config = read(root / "etc/cloud/cloud.cfg")
    default = re.search(r"(?m)^([ ]+)default_user:\s*\n((?:\1[ ]+[^\n]*\n?)*)", user_config)
    settings = default[2] if default else ""
    name = re.search(r"(?m)^ +name:\s*([^#\s]+)", settings)
    sudo = re.search(r"(?m)^ +sudo: *(?![ ]*(?:false|none|null|\[\])(?:\s|$))[^#\n]+", settings, re.I)
    groups = re.search(r"(?m)^ +groups: *[^\n]*\bsudo\b", settings)
    check("sudo-user", bool(name and (sudo or groups)), "Cloud-init defines a sudo-capable default user.")

    template_path = args.template or (here / "../packer/codeaf.pkr.hcl")
    template = read(template_path)
    if args.cloud == "aws":
        block = template.partition('source "amazon-ebs" "codeaf"')[2].partition('\nsource ')[0]
        check("aws-imds", all(re.search(pattern, block, re.M) for pattern in (
            r'^\s*imds_support\s*=\s*"v2\.0"', r'^\s*http_tokens\s*=\s*"required"',
            r'^\s*http_put_response_hop_limit\s*=\s*1\s*$')), "AWS Packer source requires IMDSv2 with one hop.")
        if args.ami_json:
            try:
                ami = json.loads(read(args.ami_json))
                images = ami.get("Images", [ami])
                requires_v2 = bool(images) and all(image.get("ImdsSupport") == "v2.0" for image in images)
            except (ValueError, AttributeError, TypeError):
                requires_v2 = False
            check("aws-ami-imds", requires_v2, "AMI response requires IMDSv2.")
    if args.cloud == "azure":
        check("azure-agent", present(root / "usr/sbin/waagent") or present(root / "usr/bin/waagent"), "Azure Linux Agent is installed.")
        check("azure-state", not any(path.suffix.lower() in {".crt", ".cer", ".pem", ".p7m", ".pfx", ".prv"}
                                     or path.name == "ovf-env.xml" for path in files(root, "var/lib/waagent")), "Azure agent credentials are absent.")
        check("azure-deprovision", any(re.search(r'only\s*=\s*\["azure-arm\.codeaf"\]', block)
                                       and "waagent -force -deprovision+user" in block
                                       for block in template.split('provisioner "shell"')),
              "Azure build deprovisions the agent and build user.")
    if args.cloud == "gcp":
        status = read(root / "var/lib/dpkg/status")
        check("gcp-agent", any(re.search(r"^Package: (google-guest-agent|google-compute-engine)$", pkg, re.M)
                               and "Status: install ok installed" in pkg for pkg in status.split("\n\n")), "Google guest agent is installed.")
        docs = args.docs_dir or here.parent
        check("gcp-license", bool(re.search(r"^\s*image_licenses\s*=\s*var\.\w+", template, re.M))
              and any("--licenses" in read(docs / name) for name in ("README.md", "SUBMISSION.md")),
              "Google image licenses use a variable and the publication instructions document attachment.")
    return int(failures > 0)


if __name__ == "__main__":
    raise SystemExit(main())

#!/usr/bin/env python3
"""Apply allowlisted marketplace settings without evaluating shell or template input."""

import argparse
import ipaddress
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

import yaml

# Each row binds the cloud-config field, Google attribute, and local dotenv field.
FIELDS = {
    "domain": ("codeaf-domain", "CODEAF_DOMAIN"),
    "relay_domain": ("codeaf-relay-domain", "CODEAF_RELAY_DOMAIN"),
    "tls": ("codeaf-tls", "CODEAF_TLS"),
    "acme_email": ("codeaf-acme-email", "CODEAF_ACME_EMAIL"),
    "org_name": ("codeaf-org-name", "CODEAF_ORG_NAME"),
    "openrouter_api_key": ("codeaf-openrouter-api-key", "OPENROUTER_API_KEY"),
    "gh_token": ("codeaf-gh-token", "GH_TOKEN"),
    "public_ip": ("codeaf-public-ip", "CODEAF_PUBLIC_IP"),
}
ENV_FIELDS = {env: field for field, (_, env) in FIELDS.items()}
STACK = Path("/opt/codeaf")
CONFIG = Path("/etc/codeaf/config.env")
METADATA = "http://169.254.169.254"
DNS_LABEL = r"[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?"


def log(message):
    print(message, file=sys.stderr, flush=True)


def dns_name(value):
    return len(value) <= 253 and re.fullmatch(rf"{DNS_LABEL}(?:\.{DNS_LABEL})+", value) is not None


def ipv4(value):
    try:
        return str(ipaddress.IPv4Address(value))
    except ValueError:
        return ""


def acceptable(key, value):
    if not isinstance(value, str) or any(ord(char) < 32 or ord(char) == 127 for char in value):
        return False
    if key in {"domain", "relay_domain"}:
        return not value or dns_name(value)
    if key in {"openrouter_api_key", "gh_token"}:
        return re.fullmatch(r"[A-Za-z0-9_.~+/=:@-]{0,300}", value) is not None
    if key == "tls":
        return value in {"acme", "internal", "off"}
    if key == "public_ip":
        return not value or bool(ipv4(value))
    if key == "acme_email":
        return not value or ("@" in value and re.fullmatch(r"[A-Za-z0-9_.+%=-]+@[A-Za-z0-9.-]+", value) is not None)
    # The unchanged organization entrypoint places this value in a quoted YAML scalar.
    return len(value) <= 300 and not any(char in value for char in ('"', '\\')) and (not value or value.splitlines() == [value])


def merge(settings, values, source):
    for key, value in values.items():
        if key not in FIELDS:
            log(f"Ignored an unknown key from {source}.")
        elif not acceptable(key, value):
            settings.pop(key, None)
            log(f"Rejected {key} from {source}. The default applies.")
        else:
            settings[key] = value
            log(f"Read {key} from {source}.")


def dotenv(content, source):
    values = {}
    for line in content.splitlines():
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        name, sep, value = line.partition("=")
        if sep and name in ENV_FIELDS:
            values[ENV_FIELDS[name]] = value
        else:
            log(f"Ignored an unknown key or invalid line from {source}.")
    return values


def command(*args):
    result = subprocess.run(args, capture_output=True, text=True, check=False)
    return result.stdout if result.returncode == 0 else ""


def user_data():
    data = command("cloud-init", "query", "userdata")
    if not data.strip():
        fallback = Path("/var/lib/cloud/instance/user-data.txt")
        if fallback.is_file():
            data = fallback.read_text(errors="replace")
    first, _, rest = data.partition("\n")
    if first.rstrip() == "#codeaf-config":
        return dotenv(rest, "cloud-init user-data")
    if first.rstrip() != "#cloud-config":
        return {}
    try:
        document = yaml.safe_load(data) or {}
        settings = document.get("codeaf", {}) if isinstance(document, dict) else None
        if isinstance(settings, dict):
            # PyYAML uses YAML 1.1, in which an unquoted off is a boolean.
            if settings.get("tls") is False:
                mapping = next((value for key, value in yaml.compose(data, Loader=yaml.SafeLoader).value
                                if key.value == "codeaf"), None)
                if isinstance(mapping, yaml.MappingNode):
                    lexical = next((value.value for key, value in mapping.value
                                    if key.value == "tls" and isinstance(value, yaml.ScalarNode)), None)
                    if lexical == "off":
                        settings["tls"] = lexical
            return settings
    except yaml.YAMLError:
        pass
    log("Ignored an invalid codeaf map from cloud-init user-data.")
    return {}


def cloud_platform():
    fake = os.environ.get("CODEAF_FIRSTBOOT_PLATFORM")
    if fake:
        return fake
    product = Path("/sys/class/dmi/id/product_name").read_text(errors="replace").strip()
    if product == "Google Compute Engine":
        return "gce"
    return command("cloud-id").strip()


def metadata(path, *options):
    return command("curl", "--noproxy", "*", "-fsS", "--connect-timeout", "1", "--max-time", "2",
                   *options, METADATA + path).rstrip("\r\n")


def gce_attributes():
    path = "/computeMetadata/v1/instance/attributes/"
    header = ("-H", "Metadata-Flavor: Google")
    known = {attribute: key for key, (attribute, _) in FIELDS.items()}
    for attribute in metadata(path, *header).splitlines():
        if attribute and attribute not in known:
            log("Ignored an unknown Google instance attribute.")
    values = {}
    for attribute, key in known.items():
        # A successful empty response is a configured empty value, while 404 means absent.
        response = subprocess.run(
            ("curl", "--noproxy", "*", "-fsS", "--connect-timeout", "1", "--max-time", "2", *header, METADATA + path + attribute),
            capture_output=True, text=True, check=False,
        )
        if response.returncode == 0:
            values[key] = response.stdout
    return values


def public_ip(platform):
    if platform in {"aws", "ec2"}:
        token = metadata("/latest/api/token", "-X", "PUT", "-H", "X-aws-ec2-metadata-token-ttl-seconds: 60")
        if token:
            return ipv4(metadata("/latest/meta-data/public-ipv4", "-H", f"X-aws-ec2-metadata-token: {token}"))
    if platform == "azure":
        path = "/metadata/instance/network/interface/0/ipv4/ipAddress/0/publicIpAddress?api-version=2021-02-01&format=text"
        return ipv4(metadata(path, "-H", "Metadata: true"))
    if platform == "gce":
        path = "/computeMetadata/v1/instance/network-interfaces/0/access-configs/0/external-ip"
        return ipv4(metadata(path, "-H", "Metadata-Flavor: Google"))
    return ""


def atomic_write(path, content, mode=0o600):
    fd, temporary = tempfile.mkstemp(dir=path.parent, prefix=f".{path.name}.")
    try:
        with os.fdopen(fd, "w") as out:
            os.fchmod(out.fileno(), mode)
            out.write(content)
            out.flush()
            os.fsync(out.fileno())
        os.replace(temporary, path)
        directory_fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory_fd)
        finally:
            os.close(directory_fd)
    finally:
        Path(temporary).unlink(missing_ok=True)


def compose_value(key, value):
    if "\n" in value or "\r" in value:
        raise ValueError("Dotenv values must occupy one line.")
    if key == "CODEAF_ORG_NAME" and value:
        # Single quotes stop compose from interpreting dollar signs as interpolation.
        return "'" + value.replace("\\", "\\\\").replace("'", "\\'") + "'"
    return value


def update_stack_env(updates):
    path = STACK / ".env"
    lines = [line for line in path.read_text().splitlines() if line.partition("=")[0] not in updates]
    lines.extend(f"{key}={compose_value(key, value)}" for key, value in updates.items())
    atomic_write(path, "\n".join(lines) + "\n")


def render_caddy(domain, relay, tls, email):
    if not domain or tls == "off":
        return ""
    global_options = []
    if tls == "acme":
        global_options.append("\tacme_ca https://acme-v02.api.letsencrypt.org/directory")
    if email:
        global_options.append(f"\temail {email}")
    lines = ["{", *global_options, "}", ""] if global_options else []
    for site, upstream in ((domain, "codeaf:8787"), (relay, "relay:8788")):
        if site:
            lines.append(f"{site} {{")
            if tls == "internal":
                lines.append("\ttls internal")
            lines.extend((f"\treverse_proxy {upstream}", "}", ""))
    return "\n".join(lines)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--firstboot", action="store_true", help=argparse.SUPPRESS)
    parser.add_argument("--domain")
    parser.add_argument("--relay-domain")
    parser.add_argument("--openrouter-key", dest="openrouter_api_key")
    parser.add_argument("--gh-token")
    parser.add_argument("--tls")
    parser.add_argument("--acme-email")
    parser.add_argument("--org-name")
    parser.add_argument("--public-ip")
    args = vars(parser.parse_args())
    first = args.pop("firstboot")
    settings = {}
    platform = cloud_platform()
    if CONFIG.is_file():
        merge(settings, dotenv(CONFIG.read_text(), "local configuration"), "local configuration")
    if first:
        merge(settings, user_data(), "cloud-init user-data")
        if platform == "gce":
            merge(settings, gce_attributes(), "Google instance metadata")
    else:
        merge(settings, {key: value for key, value in args.items() if value is not None}, "codeaf-configure")
    tls = settings.get("tls", "acme")
    domain = settings.get("domain", "").lower()
    if not domain and tls != "off":
        address = settings.get("public_ip") or public_ip(platform)
        if address:
            domain = address.replace(".", "-") + ".sslip.io"
        else:
            log("No public address was detected. Configure a domain with sudo codeaf-configure --domain org.example.com.")
    relay = settings.get("relay_domain", "").lower()
    if relay and relay == domain:
        log("Rejected relay_domain because the organization already uses that name.")
        relay = ""
    caddy = render_caddy(domain, relay, tls, settings.get("acme_email", ""))
    atomic_write(STACK / "Caddyfile", caddy, 0o644)
    update_stack_env({
        "CODEAF_PUBLIC_DOMAIN": domain,
        "CODEAF_ORG_RELAY_URL": f"https://{relay}" if relay else "",
        "CODEAF_RELAY_TRUST_PROXY": "on" if relay else "off",
        "CODEAF_TRUSTED_PROXIES": "172.16.0.0/12" if caddy else "",
        "COMPOSE_PROFILES": "tls" if caddy else "",
        "CODEAF_BIND": "127.0.0.1",
        "CODEAF_RELAY_BIND": "127.0.0.1",
        "AGENTFIELD_BIND": "127.0.0.1",
        "CODEAF_ORG_NAME": settings.get("org_name", ""),
        "OPENROUTER_API_KEY": settings.get("openrouter_api_key", ""),
        "GH_TOKEN": settings.get("gh_token", ""),
    })
    atomic_write(CONFIG, "".join(f"{FIELDS[key][1]}={value}\n" for key, value in settings.items()))


if __name__ == "__main__":
    main()

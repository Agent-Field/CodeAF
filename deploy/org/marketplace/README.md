# Cloud marketplace images for the self-hosted stack

This folder turns [`deploy/org`](../README.md) into virtual machine images for the AWS, Microsoft (Azure) and Google Cloud marketplaces: one
Ubuntu 24.04 machine with Docker, the six default containers of the stack already on its disk (pinned by digest), Caddy for HTTPS, and a first-boot
step that makes the secrets. The same Packer template and the same provisioning scripts build all three, and a fourth local source builds the
same image with QEMU so it can be booted and checked without a cloud account.

What is in the way of listing is paperwork, not engineering: [SUBMISSION.md](SUBMISSION.md) lists every form field and who has to supply it, and
[GETTING-STARTED.md](GETTING-STARTED.md) is the buyer-facing guide the listings link to. Nothing in this folder needs a cloud credential to be
validated, and nothing has been published to a cloud.

## What the image is

| Piece | Where on the image |
| --- | --- |
| The stack: `compose.yaml`, `setup.sh`, `operator-link.sh`, `.env.example` (byte-identical copies of `deploy/org`) | `/opt/codeaf` |
| The compose override that turns builds and pulls off and adds Caddy | `/opt/codeaf/compose.marketplace.yaml` |
| Image references by digest, written at build time from `ORG_TAG` | `/opt/codeaf/images.lock.env`, `/opt/codeaf/IMAGES` |
| Secrets and the operator's settings, written on the first boot | `/opt/codeaf/.env`, `/etc/codeaf/config.env` (both root-only) |
| The one-time operator link | `/root/codeaf-operator-link` (root-only) and the login message |
| Licenses, notices and the software bill of materials | `/usr/share/doc/codeaf/` |

Nothing secret is in the image. The first boot (`codeaf-firstboot.service`) runs the stack's own `./setup.sh`, applies the settings the buyer passed through
the cloud's launch-time metadata, writes a marker, and the stack starts (`codeaf.service`). A reboot never repeats it.

**Hosted chats (the `sessionhost` profile) are off.** Its cloud-metadata guardrails are untested on cloud machines, and the image does not enable the profile.

### Configuration keys

All optional. One set of names, in three spellings that map one to one: the `codeaf:` map of a `#cloud-config` (AWS user data, Azure custom data),
Google instance metadata attributes, and the names in `/etc/codeaf/config.env`. Any other key is ignored. First boot reads, later winning, the file, then the
cloud-init user data, then (on Google only) the metadata attributes.

| cloud-config key | Google attribute | `config.env` name | Effect |
| --- | --- | --- | --- |
| `domain` | `codeaf-domain` | `CODEAF_DOMAIN` | `CODEAF_PUBLIC_DOMAIN`; the Caddy site address |
| `relay_domain` | `codeaf-relay-domain` | `CODEAF_RELAY_DOMAIN` | a second Caddy site for the relay; `CODEAF_ORG_RELAY_URL`; `CODEAF_RELAY_TRUST_PROXY=on` |
| `openrouter_api_key` | `codeaf-openrouter-api-key` | `OPENROUTER_API_KEY` | the same name in the stack's `.env` |
| `gh_token` | `codeaf-gh-token` | `GH_TOKEN` | the same name in the stack's `.env` |
| `org_name` | `codeaf-org-name` | `CODEAF_ORG_NAME` | the same name in the stack's `.env` |
| `tls` | `codeaf-tls` | `CODEAF_TLS` | `acme` (default), `internal` (Caddy's own authority), `off` (no Caddy) |
| `acme_email` | `codeaf-acme-email` | `CODEAF_ACME_EMAIL` | Caddy's global `email` |
| `public_ip` | `codeaf-public-ip` | `CODEAF_PUBLIC_IP` | overrides the detected address used for the automatic name |

With no `domain` and TLS on, the machine uses `<a-b-c-d>.sslip.io` built from its public IPv4 address (read from the cloud's metadata service). With no
address either, only the six services run and the login message says how to set a domain.

## Build one image

Every cloud is built by one command, from the same provisioners:

```sh
deploy/org/marketplace/scripts/build.sh --cloud aws   --org-tag <12-character commit id or dev>
deploy/org/marketplace/scripts/build.sh --cloud azure --org-tag <...>
deploy/org/marketplace/scripts/build.sh --cloud gcp   --org-tag <...>
deploy/org/marketplace/scripts/build.sh --cloud qemu  --org-tag <...>     # local, no account (see "Build and boot it locally")
```

`build.sh` resolves `ORG_TAG` to digests in the registry and writes the lock file, makes the software bill of materials and the third-party notices
(`assurance/`), then runs `packer init` and `packer build -only=<source>.codeaf`. Pin a commit id for anything you publish: `dev` moves. The
credentials come from the environment, never from a file in this folder:

| Cloud | Source | Credentials | Output |
| --- | --- | --- | --- |
| AWS | `amazon-ebs.codeaf`, `us-east-1`, IMDSv2 required, AMI registered with `imds_support = "v2.0"` | the usual `AWS_*` variables | an AMI id |
| Azure | `azure-arm.codeaf`, Canonical Ubuntu 24.04 Gen2, generalized with `waagent -force -deprovision+user` | `ARM_CLIENT_ID`, `ARM_CLIENT_SECRET`, `ARM_SUBSCRIPTION_ID`, `ARM_TENANT_ID` | a Compute Gallery image version |
| Google | `googlecompute.codeaf`, family `ubuntu-2404-lts-amd64` | `GOOGLE_APPLICATION_CREDENTIALS`, `CODEAF_GCP_PROJECT_ID` | an image in the project |
| local | `qemu.codeaf`, KVM, the Ubuntu cloud image | none | a qcow2 file |

### Publish

- **AWS.** The AMI is built in `us-east-1`. In Partner Central, add a version with the AMI id and the IAM access role, and, for the
  CloudFormation delivery option, upload `aws/codeaf-ami.cfn.yaml` to a public S3 bucket and give the parameter name `ImageId`.
  The template launches one instance with IMDSv2 required and a hop limit of 1; it takes the domain, the two keys (hidden), the instance type
  and the allowed address as parameters. Use "Test this version" first.
- **Azure.** `azure/publish-image.sh init` creates the resource group, the Compute Gallery and the image definition (Linux, Generalized, Hyper-V V2);
  build with `build.sh --cloud azure` (the template writes the image version into that gallery); `show` prints the version's resource id;
  `share-with-partner-center` registers the `Microsoft.PartnerCenterIngestion` provider and gives the "Compute Gallery Image Reader" role to the two
  Partner Center service principals. `from-vhd` makes the image version from a VHD already in a storage account instead of from a Packer build.
  Every verb takes `--dry-run`. The resource id is what the VM offer's plan asks for.
- **Google.** Build with `build.sh --cloud gcp -var 'gcp_image_licenses=["<license>"]'`. The license name comes from the Producer Portal's Deployment
  Package section once the vendor account exists; the build attaches it (the equivalent of `gcloud compute images create ... --licenses`). The image
  name must be new every month (`agentfield-ubuntu2404-codeaf-x86-64-<yyyymmdd>`). `gcp/terraform` is the deployment package: zip it, upload it
  to a Cloud Storage bucket with object versioning, and set the image variable to the image the Marketplace copies.

## Check without an account

```sh
deploy/org/marketplace/scripts/install-tools.sh          # packer, terraform, cfn-lint, shellcheck into ~/.local/bin (checksummed)
deploy/org/marketplace/scripts/validate.sh               # what CI runs on a pull request
```

`validate.sh` needs no Docker and no credentials. It runs `packer fmt -check` and `packer validate` for all four sources, `cfn-lint` on the
template, `terraform fmt -check`, `init -backend=false` and `validate` on the Google package, a check that every metadata key the Terraform sets is one
the first boot reads (and the reverse), `bash -n` and `shellcheck` on every script, the policy self-check's own test, and the Azure script's test with a
fake `az`. `.github/workflows/marketplace-validate.yml` runs it on any pull request that touches this folder. The same workflow can build one cloud
by `workflow_dispatch`, and only when that cloud's secrets exist; without them the jobs skip. Google's monthly rebuild is in the workflow as a commented-out
schedule: turn it on when the Google listing is live.

### The policy self-check

`scripts/policy-check.sh [--root DIR] [--cloud none|aws|azure|gcp]` prints `PASS` or `FAIL` for each rule the marketplaces' image policies share: no
`authorized_keys`, no SSH host keys, SSH password sign-in off, root locked, no default or empty password, empty history files, cloud-init cleaned, an
empty `machine-id`, no secrets in files or in the baked images' environment, and an image that never ran the stack. The cloud options add IMDSv2 and hop
limit 1 (AWS), the Azure Linux agent and a deprovisioned state (Azure), and the guest environment and the license-attach step (Google). The last
provisioner runs it on the machine being built; `scripts/policy-check-image.sh` runs it offline against a finished disk file. `policy-check-test.sh`
proves the script itself: a clean tree passes, and for each rule a tree with exactly that violation fails with that rule's id.

## Build and boot it locally

The image can be built and booted with no cloud account, on a machine that has Docker but not QEMU or `/dev/kvm` permission: a builder container
(`tools/builder.Dockerfile`: QEMU, Packer, tools to read a disk image) runs with `--device /dev/kvm`. `tools/lab.sh up|sync|exec|get|status` drives it;
files travel as tar streams, not bind mounts.

```sh
deploy/org/marketplace/scripts/local-build.sh            # qemu image into the volume mkt-scratch, about 15 to 30 minutes
deploy/org/marketplace/scripts/local-boot-test.sh all    # first boot, configuration, reboot, metadata block, offline policy check, no outbound access
```

`local-boot-test.sh` boots the image under KVM (2 vCPU, 4 GB), one guest at a time, and prints `PASS` or `FAIL` for each check:

| Subcommand | What it shows |
| --- | --- |
| `c2` | with no user data, all six default services are healthy; two fresh copies get different secrets and SSH host keys; the operator link is in the login message and the root-only file |
| `c3` | a `#cloud-config` with a domain and keys is applied; Caddy serves HTTPS on it (`tls: internal`), the server answers `"scheme": "https"`, the link names the domain; the `acme` Caddyfile validates |
| `c4` | after a reboot the stack returns, the secrets and the link are unchanged, first boot did not run again |
| `c5` | a container cannot reach `169.254.169.254` or `fd00:ec2::254` (the metadata service, emulated off the host) while the host can; the same after a reboot |
| `c6` | the policy check passes on the pristine disk and fails on a disk that was booted once and on one with planted violations |
| `c7` | with all outbound access off the stack still starts: nothing is pulled or built at boot |

What these checks cannot show is written down in [SUBMISSION.md](SUBMISSION.md) and in the "Not proven locally" list below.

## Assurance

`assurance/scan-images.sh <lock-file>` runs trivy on each of the six default images and Caddy by digest and prints the critical and high findings
per image; it suppresses nothing and exits non-zero only with `--fail-on-high`. `assurance/scan-image-fs.sh` scans the operating-system packages and
installed tools of a built disk. `assurance/make-sbom.sh` writes an SPDX bill of materials for each image and the disk; `assurance/make-notices.sh`
turns them into `THIRD_PARTY_NOTICES.md` and a folder of license texts, which the build installs on the image (Google requires the license texts and a
component list; GPL and LGPL components carry a source offer).

**What the scans found on the last local build** (trivy 0.70 with its database of 2 December 2026; the full lists are in the build's receipts, not committed).
Nothing is suppressed, and no scan found a secret. Critical findings, by image:

| Image | Critical findings | Would a bump clear them? |
| --- | --- | --- |
| codeaf, which the relay and the runner also use | zlib1g CVE-2023-45853, libsqlite3-0 CVE-2025-7458, openssh-client CVE-2026-60002 (Debian 12 packages, no fixed version yet) | Not by rebuilding on the same base; a newer Debian base might clear some |
| PR-AF | zlib1g CVE-2023-45853; Go standard library CVE-2025-68121 (v1.23.12, fixed in Go 1.24.13, 1.25.7 and 1.26) | The Go one, by building with a newer Go |
| SWE-AF | the three Debian packages above, the Go standard library CVE-2025-68121, and `gh` 2.23.0 CVE-2024-52308 and CVE-2026-48501 (no fixed version in Debian 12) | The Go one by a newer Go; `gh` by installing GitHub's own release instead of the Debian package |
| AgentField | none (3 high) | |
| Caddy | none in 2.11.9 (5 high). The earlier pin, 2.10.2, had 5 critical and 80 high, so the pin is now 2.11.9 | Done: a version bump of the pin |

High findings, in the same order: codeaf 53, PR-AF 68, SWE-AF 79, AgentField 3, Caddy 5. The three images that carry critical findings are built from this
repository's `deploy/org` Dockerfiles, so changing them is outside the marketplace folder.

The operating system scan found, in 675 packages, critical and high findings only in the kernel packages (`linux-modules`, `linux-headers`, `linux-tools`,
`linux-libc-dev`). The local build started from a cached Ubuntu base that still carried kernel 6.8.0-147 beside the upgraded 6.8.0-151; 702 of the 147
findings are fixed in 151, and the 151 findings (26 critical, 327 high) have no fixed version in Ubuntu's tracker yet. A cloud build starts from the
cloud's current Ubuntu image, so it should carry one kernel, but that is unproven. AWS's policy refuses an image with unpatched critical or high
findings: before submitting, rebuild, rescan, and decide which remaining ones to accept or to fix by moving to newer upstream images
(`assurance/scan-images.sh --fail-on-high` makes a scan exit non-zero on them).

## Metadata service blocking

A host nftables table (`etc/codeaf/metadata-block.nft`, loaded by `codeaf-metadata-block.service` before Docker starts) rejects forwarded traffic from
containers to `169.254.0.0/16` and `fd00:ec2::254`, except DNS (port 53 to `169.254.169.253` and `169.254.169.254`, where AWS and Google run their resolvers).
The host's own traffic is unaffected, so the first boot can still read the cloud's metadata. This is why the keys a buyer passes at launch are safe from the
containers; on AWS the instance additionally requires IMDSv2 with a hop limit of 1. It is a host rule, not a codeaf feature: see "Known limits" in
`deploy/org/README.md`.

## Not proven locally

- **A real certificate.** Let's Encrypt cannot issue to a name that does not resolve to the test machine. What is proven: the Caddyfile for `tls: acme` validates,
  and the HTTPS path through Caddy works end to end with Caddy's own authority (`tls: internal`). Issuance, renewal and the `sslip.io` fallback are unproven.
- **Anything on a cloud.** The AWS, Azure and Google builds were validated (`packer validate`) and never run; the CloudFormation template and the Terraform
  package were linted and validated, never deployed; the Azure script was exercised only against a fake `az`. Cloud metadata services (the automatic name,
  Google attributes) are emulated.
- **The real cloud's first boot.** Every local boot reads its configuration from a NoCloud seed, not from the EC2, Azure or Google datasource. With a seed that
  holds only the two metadata fields, Ubuntu's cloud-init 26.2 chose no datasource at all, so the SSH-based checks give the seed an empty `user-data` file.
  The first boot's own reads of the cloud's metadata (the public address, Google's `codeaf-*` attributes) are exercised against an emulated endpoint.
- **A Terraform plan.** `terraform validate` passes and the CFT metadata validates; a `terraform plan` needs a Google project and was not run.
- **Marketplace review.** Whether a reviewer accepts the one-time operator link as the initial sign-in, and whether Google wants `gcloud` on the image, are questions for
  the cloud's seller team (see SUBMISSION.md).

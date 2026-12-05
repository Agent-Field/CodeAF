# Marketplace submission checklist

What each cloud's listing form asks for, and where we stand. This page is for the person filling the forms in once the seller
accounts exist. [README.md](README.md) says how the images are built and published; [GETTING-STARTED.md](GETTING-STARTED.md) is the
buyer-facing guide the listings link to.

**Status words.** `ready` means the technical piece exists in this folder and was exercised as far as it can be without an account.
`waiting on account` means the value only exists after a seller account does (a license name, an AMI id, a service principal).
`business decision` means a person has to choose it; nothing in the build can.

Nothing here was submitted to a cloud. Every value in `<angle brackets>` is a placeholder.

## 0. Decisions that every listing needs (business)

| Item | Why it is needed | Status |
| --- | --- | --- |
| Legal entity that owns the listings, and its country | AWS paid eligibility, Microsoft business verification (no sole proprietors), Google supported-region incorporation | business decision |
| End-user license agreement | Apache-2.0 covers the software; every cloud also asks for terms the buyer accepts. AWS and Microsoft offer a standard contract, Google asks for a license or terms link | business decision |
| Privacy policy URL | Required by Microsoft (offer listing) and Google; AWS asks for support and refund terms | business decision |
| Support contact and process (name, email, phone, hours) | All three. Microsoft wants a partner support contact and an engineering contact, with phone numbers as digits and spaces only | business decision |
| Pricing | The plan assumes free, bring-your-own-key. Charging later needs metering work that is not in this folder | business decision |
| Product name, tagline, long description, logos, screenshots | Every listing. Draft copy is in section 1 | business decision (copy is drafted) |
| Who watches CVEs and rebuilds | A new image for each critical or high finding on all three; Google also wants a rebuilt, newly named image every month. The last local scan still lists critical and high findings (README, "Assurance"), so a first submission needs a fresh rebuild and a triage first | business decision |
| Whether hosted chats (the `sessionhost`) stay off | Plan assumes off for v1; its cloud-metadata guardrails are untested on cloud machines | business decision (default: off) |
| Whether to keep the automatic `<ip>.sslip.io` name when no domain is given | A third-party wildcard DNS service is a dependency a reviewer may ask about; it only affects first-run convenience | business decision |
| Three questions to put to the cloud's seller team | AWS: is a web-app login with a password the buyer chooses after a one-time operator link acceptable under the "no password authentication" policy (the policy's exception for non-administrative web applications seems to cover it)? Microsoft: does a bring-your-own-license VM plan avoid the tax and payout profiles? Google: does a free-only vendor need a payment profile? | waiting on account |

## 1. Draft listing copy (all clouds)

- **Name:** codeaf organization server (self-hosted)
- **Tagline (about 80 characters):** Run your own codeaf organization: server, relay and coding agents on one VM.
- **Short description:** A ready-to-run virtual machine of the self-hosted codeaf stack. One machine runs the organization server people join
  with their codeaf desktop apps, the organization's own relay, the AgentField control plane, and the two agent nodes that turn an issue into a
  pull request (SWE-AF) and review one (PR-AF). Every container image is already on the disk; nothing is downloaded when it starts.
- **Long description:** Launch the image, point a DNS name at it (or use the automatic name), open ports 80 and 443, and sign in with the one-time
  operator link shown when you connect. Add an OpenRouter key and a GitHub token to put the agents to work. The software is open source (Apache-2.0).
  You bring the model and GitHub keys; there is no charge from us. The image blocks its containers from the cloud's metadata service, keeps the keys
  you give it in a root-only file, and generates every secret on its first start, so no two machines share one.
- **Disclosures to include (AWS and Microsoft ask for them):** the image needs outbound internet for TLS certificates (Let's Encrypt) and for the
  model and GitHub APIs you configure; it contacts no service of ours. List: `letsencrypt.org` (certificates), `openrouter.ai` (models), `github.com` (repositories). The automatic `<ip>.sslip.io` name is resolved by
  the buyer's computer and by Let's Encrypt; the image itself never contacts `sslip.io`.
- **Recommended size:** 2 vCPU and 8 GiB of memory (the stack needs about 4 GiB free) and 30 GiB of disk. AWS `t3.large`, Azure `Standard_D2s_v5`,
  Google `e2-standard-2`.
- **Ports to open:** 80 and 443 to the internet (certificate issuance and HTTPS); 22 only from an address you trust.
- **Default user:** `ubuntu` (key-based sign-in only; no password sign-in).

## 2. AWS Marketplace (AMI, free, plus "AMI with CloudFormation")

Where: AWS Partner Central, Products and services, Create product (Software, AMI-based). A product is a draft first; each card under
"Complete your listing" is submitted as its own change request.

| Step and field | Value | Status |
| --- | --- | --- |
| Seller registration in Partner Central (identity check, legal name, business tax id, alliance lead) | A free product needs only the public profile step: no tax form, no bank account | waiting on account |
| Product name (2 to 72 characters, unique) | `codeaf organization server (self-hosted)` | ready |
| Product type, software type | Software, AMI-based | ready |
| Short and long description, highlights, categories, keywords, product logo (public URL) | Section 1 copy; categories and keywords are a choice | business decision |
| Resource links, support information | Support contact, documentation URL (the hosted getting-started page) | business decision |
| Regions | Build in `us-east-1`; add the regions you sell in. The AMI must be region-agnostic and unencrypted: it is | ready |
| Instance types | `t3.large` recommended, plus the sizes in the CloudFormation `InstanceType` list | ready |
| Version title (up to 64 printable characters, not `latest`) | `1.0.0` (or the `ORG_TAG` commit id) | ready |
| Release notes (up to 30,000 characters) | Written from `/opt/codeaf/IMAGES` and the CVE report of the build | ready |
| AMI id | Printed by `scripts/build.sh --cloud aws` | waiting on account |
| IAM access role ARN (gives Marketplace read access to the AMI) | Created by the seller after the account exists | waiting on account |
| OS and OS version | Ubuntu, 24.04 | ready |
| OS user name | `ubuntu` | ready |
| Scanning port | `22` | ready |
| Delivery methods | AMI (standalone) and AMI with CloudFormation | ready |
| Standalone: recommended instance type | `t3.large` | ready |
| Standalone: usage instructions (up to 4,000 characters) | The "Launch" and "First sign-in" parts of GETTING-STARTED.md, inline | ready |
| Standalone: security group recommendations (1 to 25 rules) | tcp 80 and tcp 443 from your chosen CIDR; tcp 22 from your own address only | ready |
| Standalone: access endpoint URL | `https`, port `443`, empty path | ready |
| CloudFormation: delivery option title, short (1,000) and long (3,000) description, usage instructions | From section 1 | ready |
| CloudFormation: template link (S3 URL) | `aws/codeaf-ami.cfn.yaml` uploaded to a public bucket the seller owns | waiting on account |
| CloudFormation: AMI parameter name | `ImageId` | ready |
| CloudFormation: architecture diagram (S3 URL, 1560x878 or 1560x3120 pixels) | One VM, one security group, an optional Elastic IP; to be drawn with AWS's icon set | business decision (drawing) |
| Template launches in every enabled region (AWS suggests TaskCat) | `cfn-lint` passes here; a launch in each region needs an account | waiting on account |
| Self-service "Test this version" (AMI scan, under an hour) | Run it before submitting; the policy self-check of this folder predicts it | waiting on account |
| Pricing model | Free | ready |
| EULA, refund policy | AWS's standard contract is available; a refund policy is asked for even when free | business decision |
| Countries | Choice | business decision |
| Allowlisted test accounts while the product is Limited | The seller's own account ids | waiting on account |

Policies the image was built against (AMI-based product requirements): no hardcoded secrets or authorized keys, SSH password sign-in off, root
locked, a sudo-capable user, IMDSv2 required with a hop limit of 1 on the instance, built in `us-east-1`, no encrypted snapshot or file system,
no critical or high unpatched vulnerability, and an image not older than two years. The two-year age limit means a rebuild at least that often;
CVE findings carry a due date, after which the version is restricted.

## 3. Microsoft Marketplace (Azure Virtual Machine offer, bring-your-own-license plan)

Where: Partner Center, Marketplace offers, New offer, Azure Virtual Machine.

| Step and field | Value | Status |
| --- | --- | --- |
| Enrollment in the Microsoft AI Cloud Partner Program and the Commercial Marketplace program (Entra work account, legal name and address, business registration number, publisher name and id) | A sole proprietor cannot be verified; verification takes three to five business days | waiting on account |
| Tax profile and payout profile | Probably not needed for a bring-your-own-license plan; confirm with Partner Center support | waiting on account |
| Offer id and offer alias | `codeaf-organization` (the id cannot change) | ready |
| Offer name (200 characters, no emoji) | `codeaf organization server (self-hosted)` | ready |
| Search results summary, short description, description (HTML allowed) | Section 1 copy | business decision (copy is drafted) |
| Privacy policy link | Our site | business decision |
| Product information links, customer support links | Documentation and support pages | business decision |
| Partner support contact, engineering contact (name, email, phone as digits and spaces) | Our team | business decision |
| Logo: large 216x216 to 350x350 PNG (medium 90x90 and small 48x48 optional) | Flat colour, no text, no white or black background | business decision |
| Screenshots: up to five PNG at 1280x720, each with a caption | The sign-in page, People, a factory job | business decision |
| Preview audience (subscription ids that can see the hidden preview) | The seller's own test subscription | waiting on account |
| Plan name and plan id | `standard` | ready |
| Plan pricing | Bring-your-own-license | business decision |
| Plan availability and markets | Choice | business decision |
| Operating system family and vendor, friendly name | Linux, Ubuntu, `Ubuntu 24.04 LTS` | ready |
| Recommended VM sizes (up to six) | `Standard_D2s_v5` (2 vCPU, 8 GiB) and `Standard_D4s_v5`; a 4 GiB size such as `Standard_B2ms` is too small for the stack and is left out | ready |
| Open ports | tcp 22 (see the SSH note below), tcp 80, tcp 443 | ready |
| Properties: supports VM extensions | Yes (Azure Linux agent installed) | ready |
| Properties: supports cloud-init configuration | Yes: `customData` carries the config (README, "Configuration keys") | ready |
| Properties: supports backup, accelerated networking, NVMe, hibernation, Entra sign-in | Not claimed in v1 | ready |
| Properties: supports remote desktop/SSH | Leave unchecked: SSH works with a key | ready |
| Image type and SKU id | x64 Gen 2, SKU id `codeaf-org-gen2` | ready |
| VM image: version number and source | Compute Gallery image version `1.0.0`, shared with Partner Center by `azure/publish-image.sh share-with-partner-center` | waiting on account |
| Security type | Trusted launch supported (the image definition says so) | ready |
| Data disks | None | ready |
| Review and publish contacts, "Go live" sign-off | Our team | waiting on account |

The certification tool checks the bash history, the Azure Linux agent, users and passwords, SSH keys, DNS resolution and the generalized state.
`waagent -force -deprovision+user` is the last step of the Azure build, and the policy self-check looks for those same things. Microsoft publishes
no calendar time for certification; plan on weeks.

## 4. Google Cloud Marketplace (VM product, free, Terraform deployment package)

Where: Producer Portal, after a Partner Engineer enables it. The portal's own field list is only visible to enabled vendors, so the rows below
mark what the documentation names and what it does not.

| Step and field | Value | Status |
| --- | --- | --- |
| Partner Network membership (Partner Advantage, Build track), incorporation in a supported region, vendor account, payment profile | The documentation lists a payment profile among the requirements; whether a free-only vendor needs one is an open question for the Partner Support Desk | waiting on account |
| Marketplace Vendor Agreement, Onboarding Validation Form, Project Info Form | Signed by a Partner Admin | waiting on account |
| Two Cloud projects (`<vendor>-dev` and `<vendor>-public`) with the IAM grants the setup guide lists | Created by the seller | waiting on account |
| Product id and product type | `codeaf-organization`, VM (cannot be changed after creation) | ready |
| Product name, tagline, image (logo), overview description | Section 1 copy | business decision (copy is drafted) |
| Categories (up to two), logo and screenshot sizes, support information, terms | The portal says; sizes were not in the public documentation | business decision |
| Getting Started document, hosted on our own site, sent to the Partner Engineer as a draft | Start from GETTING-STARTED.md | business decision (hosting) |
| Pricing model | Free (reviewed in up to four business days) | ready |
| VM license name ("VM license" in the portal's Deployment Package section) | Passed to the build as `-var gcp_image_licenses=...`; attached with `gcloud compute images create ... --licenses LICENSE` | waiting on account |
| Image name | `agentfield-ubuntu2404-codeaf-x86-64-<yyyymmdd>`, new and unique every month | ready |
| Marketplace-owned images switched on, image variable and `xGoogleProperty` | `gcp/terraform` carries the variable and `metadata.display.yaml` marks it `ET_GCE_DISK_IMAGE` | ready |
| Deployment package: Terraform, custom (UI deployment); package stored in a Cloud Storage bucket with object versioning | `gcp/terraform`, zipped | waiting on account |
| Test file `marketplace_test.tfvars` and the verification `terraform plan` | Present; the plan needs a project | waiting on account |
| Deployment IAM roles for the customer | `roles/compute.instanceAdmin.v1` and `roles/compute.securityAdmin` (to create the instance and the firewall rules) | ready |
| Default zone and machine type | `e2-standard-2` | ready |
| Open source compliance: a license text file and a list of components on the image | `/usr/share/doc/codeaf/THIRD_PARTY_NOTICES.md`, `licenses/` and `sbom/`; GPL and LGPL source offer in the notices | ready |
| Consumption-tracking label on the resources | The Terraform sets `product` and `deployment` labels on the VM; the label the portal names is added once it is known | waiting on account |
| Docs list `gcloud`, `ssh`, `sshd`, `curl`, a DHCP client and Python on the image | `gcloud` is not installed; ask the Partner Engineer whether it is required | waiting on account |
| Monthly rebuild | Off until turned on: the schedule in `.github/workflows/marketplace-validate.yml` is commented out | business decision |
| Reviews: Product Details (2 to 5 business days), Pricing (up to four), Deployment Package (up to two weeks) | | waiting on account |

## 5. After the first submission

- **AWS:** add a new version for every release or CVE fix; a restricted version must still be supported for 90 days.
- **Microsoft:** a published image version cannot be edited, only deprecated; publish a higher version number for a fix.
- **Google:** rebuild and republish monthly under a new image name.

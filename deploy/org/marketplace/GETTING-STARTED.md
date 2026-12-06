# Getting started with the codeaf organization server (self-hosted VM)

This is a draft of the buyer-facing guide. Google Cloud Marketplace requires the guide to be hosted on our own site and linked from the
listing; AWS and Microsoft take the same text as usage instructions. Copy it to the site, keep it in step with the image, and replace the
bracketed placeholders.

The image runs one organization of [codeaf](https://github.com/Agent-Field/codeaf) on a single virtual machine: the organization server
people join with their desktop apps, the organization's own relay, the AgentField control plane, and the factory nodes SWE-AF (builds an issue
into a pull request) and PR-AF (reviews one). Every container image is already on the disk, so the stack starts without downloading anything.

## What you need

- A virtual machine of at least 2 vCPU and 8 GiB of memory (the stack needs about 4 GiB free) and 30 GiB of disk.
- Ports 80 and 443 open to the internet: they carry the HTTPS certificate request and the traffic. Open port 22 only to an address you trust.
- A DNS name pointing at the machine's public address. Password sign-in only works over HTTPS on a real name, so this is the one thing you have
  to bring. If you give none, the image uses `<address-with-dashes>.sslip.io` (for example `203-0-113-10.sslip.io`), a public service that resolves
  such names to the address in them; use a name of your own for anything you keep.
- For real work: an OpenRouter key and, to let the agents clone private repositories and open pull requests, a GitHub token. Both are optional at launch.

## Launch

Pick the way for your cloud. Each passes the same optional settings (the table in the next section).

**AWS.** Launch the stack from the "AMI with CloudFormation" delivery option and fill in the parameters: the domain, the two keys (hidden as you type),
the instance size and the address allowed to use SSH. Or launch the AMI by itself, connect over SSH as `ubuntu` with your key pair, and run
`sudo codeaf-configure --domain <name> --openrouter-key <key>` (see "Change the settings later").

**Azure.** Create the virtual machine from the offer. To pass settings, paste a cloud-config into **Custom data** on the Advanced tab:

```yaml
#cloud-config
codeaf:
  domain: org.example.com
  openrouter_api_key: <your OpenRouter key>
  gh_token: <your GitHub token>
```

**Google Cloud.** Deploy from the listing; the form asks for the same values. With the command line, they are instance metadata, for example
`--metadata=codeaf-domain=org.example.com,codeaf-openrouter-api-key=<key>`.

Then create a DNS record for the name that points at the machine's public address. Wait a minute or two: on the first start the machine makes its
own secrets and starts the six services, and Caddy asks Let's Encrypt for a certificate as soon as the name resolves.

## Settings

| Setting | Cloud-config key | Google metadata key | What it does |
| --- | --- | --- | --- |
| Domain | `domain` | `codeaf-domain` | The public name, no `https://`. Empty: the automatic name |
| Relay domain | `relay_domain` | `codeaf-relay-domain` | A second name for the organization's relay, so members' computers can pair through it |
| OpenRouter key | `openrouter_api_key` | `codeaf-openrouter-api-key` | The model key the agents use |
| GitHub token | `gh_token` | `codeaf-gh-token` | Lets the agents clone, push and open pull requests |
| Organization name | `org_name` | `codeaf-org-name` | Shown to people who join |
| TLS mode | `tls` | `codeaf-tls` | `acme` (default, Let's Encrypt), `internal` (Caddy's own authority, for a private name), `off` |
| Certificate email | `acme_email` | `codeaf-acme-email` | Where Let's Encrypt may send expiry notices |
| Public address | `public_ip` | `codeaf-public-ip` | Overrides the address used for the automatic name |

Anything else in the cloud-config is ignored. The keys are written to a root-only file on the machine; the machine's containers cannot reach the cloud's
metadata service, where launch-time values are also stored, because the image blocks that address from them.

## First sign-in

1. Connect: `ssh ubuntu@<address>`. The login message shows the **operator link** while it can still be used. `sudo cat /root/codeaf-operator-link`
   holds the first link the machine made.
2. Open that `codeaf://factory/join?operator=true...` link in the codeaf desktop app (or paste it into **Join an organization...**) and choose a
   username and a password. Whoever uses the link first becomes the operator, so keep it to yourself until you have. It works once and for 24 hours; if
   nobody has claimed the organization by then, run `sudo systemctl restart codeaf` and connect again: the server issues a fresh link and the login
   message shows it.
3. In **Settings, Organizations, People**, use **Invite someone** and send the invite link to the next person.

`sudo codeaf-status` shows the services, the name the server answers on and whether the operator link can still be used.

## Change the settings later

```sh
sudo codeaf-configure --domain org.example.com --openrouter-key <key> --gh-token <token>
```

It merges the new values into the machine's settings file and restarts the stack. It never makes new secrets: the people, their sign-ins and the sealed
keys stay as they are.

## Look after it

- **Where state lives.** The people, their sign-ins and their stored keys are in Docker volumes on the machine's disk, and the key that seals people's own
  keys is in `/opt/codeaf/.env`. Back up both together; `deploy/org/README.md` in the repository ("State, backups and upgrades") has the commands, with
  the project directory `/opt/codeaf`.
- **Updates.** The image carries pinned container images (`/opt/codeaf/IMAGES` lists them). A new release of this product is a new machine image: launch it,
  copy the volumes and `.env` across, and retire the old machine. The operating system itself applies security updates by itself.
- **Hosted chats are off.** The stack's optional hosted-chats machine is not part of this image.
- **One machine, no high availability.** A lost disk loses the organization unless you backed it up.
- **SSH.** Only key-based sign-in works. Keep port 22 closed to the internet, or limited to your own address.

## Troubleshooting

| What you see | What to do |
| --- | --- |
| The page does not load over HTTPS | The name must resolve to the machine's address, and ports 80 and 443 must be open: Let's Encrypt connects to both. The log of the `caddy` container (`sudo docker ps`, then `sudo docker logs <container name>`) says what it is waiting for |
| "Passwords are only sent to this server over https" | The server was started without a public name. Run `sudo codeaf-configure --domain <name>` |
| No operator link | The organization was already claimed, or the stack is still starting. `sudo codeaf-status` says which |
| A service is unhealthy | `sudo codeaf-status` lists the services and their health; `sudo docker ps` shows the container names and `sudo docker logs <container name>` prints one's log |

## Support

[Support contact, hours and the place to open an issue go here.] The software is open source under the Apache-2.0 license; the components in the image
and their licenses are listed in `/usr/share/doc/codeaf/THIRD_PARTY_NOTICES.md`.

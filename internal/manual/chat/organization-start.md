# Starting an organization and Afi's set-up

## start a new organization — create an organization, name it, and say what it does

Open **Spaces**, choose **Create an organization**, enter its name, and choose **Create organization**. The desktop app starts the organization on this computer and signs you in as its first owner. The app brings the same organization back when you reopen it. To add a computer for running work, open **Factory › Computers** and choose **Add this computer**.

For an organization that already runs on a server, use **Join an organization** with an invitation or its address. Its sign-in page offers a passkey, password, or GitHub according to what that server supports.

The first time the operator signs in to an organization nobody has set up, the app opens **Start your organization**:

- **Start an organization**, "For your company or team. You invite people next.", with a **Name** and **What it does, in a line. Afi reads this.** The button is **Create** and the name. Under it: "Nothing is shared until you invite someone."
- **Join one**, "Paste an invite link someone sent you.", which opens the sign-in page for a link.
- **Just me, on this computer**, a quiet link back to Personal.

The name and the line are kept on the organization's server. Every Afi in the organization (the set-up conversation and each workstream's agent) is told them, so Afi knows what the organization does. Someone who is not the operator never sees this page; they land on Work.

## start or open a chat in your organization's desktop window

When the organization has enabled hosted chats, open its window in the desktop app to start a chat there or reopen one from the window's chat list, which also lists chats the server has shared with you. Your conversation and the work it runs stay on the organization's server. Closing the window leaves the chat running there. Personal shows the chats on your computer. See [Chats that run on the organization's server](organization-hosted-sessions.md) for sharing, sign-in and limits.

## Afi sets up the organization — one card, workstreams, teams and invites in one press

After **Create**, Afi asks: "What is on your plate this month? Tell me the way you would tell a new colleague." Answer in a few sentences, with the people and their emails if you have them.

Afi answers with one card, made with its tool `org_propose_setup`:

- **Workstreams**: each with what it is for, who is in it, and the workstreams inside it. A piece of work by the same people goes inside its area (Launch 0.9 inside Marketing); different people make a separate workstream.
- **People to invite**: each with an email (Afi never invents one; type it in the empty field) and a team, such as an Engineering team for two engineers.

Untick a workstream, a workstream inside one, or a person; remove someone from a workstream; or tell Afi what to change, and it proposes the whole card again. "Each person sees only the workstreams they are in."

NOTHING IS MADE AND NOBODY IS INVITED UNTIL YOU PRESS THE BUTTON. It counts what it makes, for example **Create 5 workstreams and invite 3 people**, and makes the teams, then the workstreams, then the ones inside them, then the invites, with each invite carrying its team and workstreams. Anyone the server did not email (no address, or a server that sends no mail) gets an invite link instead: when it is done, the page lists them with **Copy link** for each, then **Open Work**. With no one like that, the tab becomes **Work** at once.

Only the organization's operator has this conversation, and only while the organization has no workstreams.

## set-up failed — a part could not be made, press again

If a part fails, the card says which and why, for example "Hiring could not be made: … Press again to make what is left." The button then reads **Make the rest**. Pressing again makes only what is still missing: nothing is made twice, and nobody is invited twice.

## set up by hand — skip Afi's set-up

**Set up by hand**, at the top of the set-up page, skips Afi's card. Nothing is made; the organization is marked set up and the tab opens a new, empty workstream to start from. **Work** and **People** work as usual.

## Afi can't talk on the set-up page — no model key

Afi's set-up runs on the organization's server, with the organization's model key. Without one the page says: "Afi needs the organization's model key first. Add one in Settings › Organizations, or set it up by hand."

## still to set up — connect a repository, add what Afi should know

What is still missing is a "Set up" group in the Inbox, under Waiting on you, for the organization's admin (there is no Work page and no "Still to set up" block any more). Selecting a row opens it beside the list:

- **Connect a repository** · "The factory needs one before it can fix or build anything." · **Connect GitHub**, which opens the organization's Repos page.
- **Add what Afi should know** · "A brief, pricing, your brand voice. They go in the Library and every workstream can read them." · **Add files**, which opens the organization's Library. Only where the server keeps a Library.

Each row goes when it is done, or when you press "Not now", which puts it away on this computer for good.

## The first account starts the organization

The first-account link opens “Start your organization”, with “Create account” to create the organization's first account. It is not an invitation to an existing organization and does not ask you to create an operator account. The organization's sidebar has no GitHub-star promotion.

## join my company's codeaf — paste the invite link, sign in, then switch to the organization

You join an organization with the invite link its operator sent you; there is no account to make with anyone else. Open the link in the desktop app, or choose **Join an organization…** (File menu, the switcher at the foot of the strip, or Settings › Organizations) and paste it. The page is headed **Sign in to WorkAF**, or **You're invited to** and the organization's name, and it offers the ways the organization's server takes: **Continue with a passkey**, **Use a password** (a username, a password of at least 12 characters and your name, then **Join**) and **Continue with GitHub**. Signing in creates your account.

After that the organization has its own window: switch to it with the switcher, where **Personal** stays your own computer's account. Everything you make in the organization belongs to the organization, its chats run on its server, and a chat is private to you until you share it. The invite link works once, for one person, and an expired or used one says so in a sentence: ask the operator for a new one. See [Chats that run on the organization's server](organization-hosted-sessions.md) for what runs where and who can see it.

## Add or remove a member of an organization team

In **Work › Teams**, the organization's operator can open a team and use **Add members** or the **Remove** action on a member's row. Removing a teammate ends the access they had through that team. They can still sign in to the organization and use anything shared with them separately.

When the operator adds you, open **Home › For you** and select **Updates**. The notice says **Added to** and the team's name. Open it to see the team's members and work. Each new membership sends one notice, including when the operator adds you back after a removal.

## host an organization for my team — Docker Compose, Railway, Kubernetes, GKE and Terraform

An organization is a server someone runs. `docs/organizations.md` says what runs where
and who can see what, with a ten-minute path to a first hosted chat; `deploy/org/README.md`
is the operator's guide to the published images, HTTPS, backups and upgrades. `deploy/org/compose.yaml`
starts the organization server, the AgentField control plane, the two agents that build
an issue into a pull request and review one, and the factory's runners, with an
optional machine for hosted chats. Clone the repository, go to `deploy/org`, run
`./setup.sh` to generate secrets, then `docker compose up -d --build`.
`./operator-link.sh` prints a secret link: it works once, lasts 24 hours, and whoever
opens it first becomes the operator. That person invites people from People.

Public password sign-in requires HTTPS. Set `CODEAF_PUBLIC_DOMAIN` to the HTTPS
name before reading the link; a request through Docker's published port is not
loopback. With no desktop app, joining and sharing are requests to the server: see
*join or sign in to an organization from a terminal*. The Railway recipe runs separate services from the published images;
`deploy/org/railway/operator-link.sh` reads the operator link there.

For Kubernetes, start with `deploy/org/kubernetes/README.md`: one Helm chart installs the
published images on any cluster with Helm, Terraform (`existing-cluster`), or raw YAML
(`docs/install.md`), using `scripts/create-secret.sh` and `scripts/operator-link.sh`.
Cloud guides cover EKS (`docs/aws-eks.md`), AKS (`docs/azure-aks.md`), two-apply GKE
Terraform (`docs/google-gke.md`, which requires an organization-owned project, refuses
personal projects, and needs `deletion_protection = false` applied before destroy), and a
keyless local k3d trial (`docs/local.md`). Nodes, disks, ingress, egress and optional
Cloud NAT cost money; budget alerts do not cap spending.

Every service but the runners runs as one copy. Runners have separate homes and
pod-derived identities. More than one copy of the build agent requires explicit opt-in
and AgentField node-instance support. Hosted chats
default off and require UID switching and fencing; leave them off when the cluster
cannot provide both. Keys belong in the existing Kubernetes Secret, never Helm values.

## change my screen name or badge colour in an organization — your profile, and `that screen name is already in use`

In an organization window, your profile holds a screen name and a badge colour, and the organization's server keeps both, so they follow you to every computer you sign in on. The screen name is shown with you in the People list, on your card and where people pick someone to mention; your `@handle` stays what it was, and it is still the name you are mentioned and signed in by. The badge colour is the colour of your own face badge.

A screen name is 1 to 39 letters, numbers, hyphens or underscores, starting with a letter or a number; anything else answers `use 1–39 letters, numbers, hyphens or underscores, starting with a letter or number`. It must be yours alone, whatever its capitals: someone else's screen name, another member's handle, the operator's, or the handle an open invitation was made for is refused with `that screen name is already in use`. The colour is one of the twelve the app offers: `choose one of the badge colours`. Only a signed-in person changes their own profile; a bot cannot.

## Expired invitation links and your sign-ins

An expired invite stays expired when you try to copy it. An operator can make
a new link with the same choices and a fresh expiry. Copying an open link
requires a copy still held by the client that made it.

Under your organization's connection, Sessions lists your own sign-ins and
marks the current one. Ending the other sign-ins preserves your current one.

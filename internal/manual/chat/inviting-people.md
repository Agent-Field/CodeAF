# Inviting people to an organization — invite by email, a team and workstreams, Send again, joining, removing someone, linking your Slack account

## invite someone — add a person to the organization by email, with a team and workstreams

**Settings › Organizations › <organization> › People in <organization>** has **Invite someone**: an email (`name@company.com`), a **Team** (or **No team**) and the **Workstreams** they join. **Send invite** makes the invite. Only the organization's admin (the person who runs its server) sees this.

An invite is a link that works for **7 days** for one person. The person lands in the team and in exactly those workstreams the moment they join, and sees no other workstream unless someone shares it with them. A workstream inside another one takes its parent's people, so inviting someone to it puts them on the parent.

## What can a project guest do after joining?

A guest works in the projects shared with them, with the permissions each project gives them. Only organization members can import workstreams, list where requests can go, or send a request into a workstream.

Closing the link after a guest joins does not remove them: they keep the shared projects and stay a guest unless they also join as a member. To take them out, remove them in People.

## What happens if I invite the same name or address twice?

With a name alone, each invitation creates a separate one-use link. Two people can share a name and both use their own links.

Inviting the same email again updates the pending invitation with the name and team you supply and adds the selected workstreams. The same link works for another 7 days. If mail is set up, the person gets that link again. For older invitations where the server cannot retrieve the original link, it issues a new one.

## does it send an email? — Copy an invite link when the server has no mail

When the organization's server is set up to send mail, the line under the form says **They get an email with a link. Or Copy an invite link that works for 7 days.** and **Send invite** emails it.

When it is not, nothing is emailed: the button reads **Copy an invite link**, and the link is copied for you to send them yourself. The server sends mail only when whoever runs it sets `CODEAF_SMTP_URL` (`smtp://user:password@host:587`) and `CODEAF_SMTP_FROM` before `codeaf factory serve`. There is no hosted sign-up and no account outside the organization's own server.

## who has joined — the People table, Joined, Invited · Send again, Expired

The **People** table under the form lists everyone with their **Name**, **Email**, **Team**, **Workstreams** and **State**:

- **You · admin** — you; your Workstreams read **All N**.
- **Joined 10:42** — when they joined (a date once it is not today).
- **Invited · Send again** — the invite is waiting.
- **Expired · Send again** — the 7 days ran out.

**Replace invite link** (called **Send again** in some clients) makes a new link for 7 more days, emails it (or copies it), and the old link stops working. **Withdraw invite…** (in the row's menu) ends an invite nobody has used: they leave its workstreams and the tasks they were given come back to you. A joined person cannot be sent an invite again. An invite made here is listed only here, not again among the plain invite links.

## give a task to someone who hasn't joined yet — it waits until they join

An invited person is already one of their workstreams' people, marked **invited**, under the name or email they were invited with. You can make them a task's owner or the person who does it.

A task done by someone who has not joined **waits**. It is not failed, and nobody can start it for them: Start says "<name> has not joined yet; this waits until they do". When they join, every task they were given becomes theirs and can start.

## invited but never joined — Hand to someone else? after 3 days

If someone invited still has not joined 3 days after the invite, every open task waiting on them gets one Ask from Afi to its owner: **Hand to someone else?** ("Ana was invited three days ago and has not joined, so “Design the badge” has not started."). When the owner is the person who has not joined, whoever looks after the workstream is asked instead. The answers:

- **Hand it to me** — the task becomes yours to do.
- **Give it to Afi** — Afi does it (offered when the invited person was to do it).
- **Keep waiting for Ana** — nothing changes; you are asked again in another 3 days.

To give it to a colleague, use Hand to on the task. If they join while the Ask is open, it closes by itself and the task is theirs. A withdrawn or expired invite is asked about the same way.

## what a new teammate sees first — added you to, Got it, Handed to you

After joining through the link and signing in, a person lands on their organization's page, not on a setup conversation. At the top: **<Name> added you to <organization>** and **You are in N workstreams and the <team>. Your Afi and your chats are private to you.** **Got it** puts it away for good.

**Handed to you** lists the tasks someone gave them, each with who does it and its due date or what it needs. A task leaves the list once they open it. Nothing anyone said to their own Afi is visible to the newcomer.

## remove someone from the organization — Remove from, sign-ins ended, work offered to the admin

In the People table, a joined person's menu has **Remove from <organization>…**. Removing someone takes them off the People table, ends their sign-ins and stops their bots, takes them out of every team and every workstream, and gives the workstreams they owned to you. The tasks they owned are **offered to you to hand over**: they arrive in your **Handed to you**, marked as handed over by them, so nothing is left without an owner.

You cannot remove yourself: the organization belongs to the owner, and without the owner's account nobody could reach what only the owner may change. If you try, the organization server refuses with "the organization's owner cannot be removed" and nothing about your account changes: the API route `DELETE /v1/people/{handle}/sessions` answers `422` with that message for the owner's own handle.

It works the same whichever way the person joined, a named invitation or an anonymous access link: they leave the People table either way, and every share others gave them on a chat or a workstream ends, so joining again later, by a new link or the old one, brings no share back. Their spent use of the link stays spent, so a link that admitted one person does not reopen for someone else. A person who joined by a link that admits several people leaves only themselves; the others stay.

## Teams — a group you add to a workstream in one step

**Teams in <organization>** lists the organization's teams with **New team**. A team is a group of people you can add to a workstream in one step. Inviting someone with a team puts them in it when they join.

A team can name its lead: the admin picks one of the team's members, and everyone sees who leads it in the team's header, beside who made the team. A lead who leaves the team stops leading it, and the team then has no lead until the admin names another.

## Copy an existing invitation link or sign out a single organization session

The organization server lets an operator retrieve the link for an unused invitation before it expires. Copying keeps its original expiry and sends no email. **Send again** makes a fresh link.

A signed-in member can list and end their own current organization sign-ins. The operator can also list and end another member's sign-ins. Ending one sign-in keeps the person in the organization and preserves their memberships, shares and work.

## Read the organization's provisioned skill catalog

The organization server can list text skills its operator provisions in
`org-skills.json` in the organization store. Active members can browse the
catalog and read a skill at the revision they selected. Each record supplies
`id`, `name`, `owner`, `revision`, `version`, and `skill_md`. The operator
increments `revision` when replacing a record. These records are shared
across the organization as text.

The operator can set an enabled skill as a default for newly created chats or
bind it to a role on the organization roster. New chats keep their default
selection, while role bindings are checked on each turn. Scripts are disabled.
The manifest can include a `supporting_files` object that maps relative names
to text. A member can review the usage receipts for completed turns in their
own accessible chats.

The team server keeps a member's follow setting independently from team
membership. Team members and the operator can read the team's weekly spend in
a selected time zone. A charge counts against the team that owned the project
when the charge was recorded. Shared projects count once, and older charges
without a saved team attribution do not contribute to the team total.

The operator can restrict roles, skills, repositories, pipelines, triggers,
and automations for team-owned projects. These restrictions apply when a project uses the resource.
Ordinary project and resource permissions still apply. Team members can read
the policy alongside capability flags for the resource kinds the server supports.
Team collections group projects owned by that team. Access follows team
membership and policy. Suggestions skip current members even on large teams.
The resource picker labels existing rules for items outside its list as
**saved selection**. You can add another choice and submit both for validation.

## Organize private chat outputs into a private project

Organize can preview links from a chat in My space to a private project you
own. The preview shows the output revisions and costs $0. Confirm the current
preview to create shortcuts. Your chat and files stay in My space, and the
destination needs the same audience. A preview expires after two minutes.

## link your Slack account to your handle — a one-time code you post from Slack

You can link your own Slack account to your organization handle, so work that arrives from Slack can be told apart as yours. Nobody can claim an account by naming it: codeaf gives you a one-time code (`codeaf-link-` and ten letters) that lasts **30 minutes**. Post it from your Slack account in a channel the organization's Slack trigger hears. That message files no job; the account Slack says posted it becomes the link's account. Check the account it shows, then confirm it.

- A job filed from a Slack message you posted then names you by your handle, beside the Slack author. Revoking the link stops that at once; jobs filed before codeaf recorded the Slack account never name anyone.
- Suggested teams and teammates can then show how many Slack threads two linked people both posted in and how many jobs one filed from Slack that the other worked on, counted only over jobs you can read.
- Only you can start or confirm a link for yourself. The admin (operator) can see your links and revoke them; nobody else can see them, and an agent cannot.
- One Slack account belongs to one person: an account already linked to someone else cannot be linked again until that link is revoked.
- You have one linked Slack account at a time; revoke it before linking another.
- Only Slack can be linked today. Zendesk and other sources do not tell codeaf who sent a message, so they cannot prove an account.

---
kind: added
title: Organization servers read GitHub through the organization's GitHub App
pr: 3096
surface: [factory, engine, app, docs]
invalidates:
  - "A team server's Add repos listed nothing unless the host held a GitHub token, because no client could set its read grant. A team server that names a GitHub App (CODEAF_GITHUB_APP_ID and its private key) now lists exactly the repositories the App's installation was given, and reads issues only there."
  - "GitHub sign-in on an organization server always asked each person for the repo scope: every repository their account can reach, private ones included. With the organization's GitHub App as github_client_id, a person's access on the server stops at the repositories the App was installed on."
---

The App's installation is the organization's whole reach on GitHub, and an owner
of that GitHub account changes it on GitHub. A configured App comes before
GH_TOKEN and any grant; when GitHub refuses it, GET /v1/github says why in
app.problem instead of the server reading with something else. The compose
stack, the Kubernetes chart and deploy/org/README.md ("GitHub App") carry the
App's ID, owner and private key.
Only installation tokens this server minted are read as an installation's: a
ghs_ token in GH_TOKEN is read as before. A burst of reads mints one token, a
GitHub outage keeps what the App knew, a refusal is held for half a minute, and
an uninstalled or suspended App stops being used within minutes. With an App,
PUT /v1/github/grant is refused, since a grant would never be read. The engine
serves factory.github_status (hello factory.github_status) so the app shows a
hosted organization's own GitHub instead of this machine's.

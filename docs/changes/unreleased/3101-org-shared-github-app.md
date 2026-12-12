---
kind: added
title: Organization owners connect GitHub by signing in through the shared Agent-Field App
pr: 3101
surface: [factory, engine, app, docs]
invalidates:
  - "A team needed its own GitHub App and private key or a host credential for Add repos. The owner's verified GitHub App sign-in now supplies renewable read access."
  - "An earlier OAuth sign-in could keep all-repository access after a switch to a GitHub App. People using the previous app now sign in again."
---

Install the shared App, choose repositories and claim the organization through
the operator link with GitHub sign-in. Password operators can use their own App
or an explicit grant. An expired sign-in can be renewed on the same connection
with the same GitHub account, even after the operator link has been spent.
Add repos and setup list the installations' repositories the owner can open.
The server renews the grant after sign-out. Sources shows where to install the
App or change the selection and when the owner needs to sign in again.
Reopening Sources retries temporary verification and unfinished reader saves
without overwriting a newer grant. If repository discovery fails on a later
page, Sources warns about the incomplete list until a complete read succeeds.
If only one installation fails, Add repos keeps the readable repositories
and Sources names the affected account.
Shared App mode requires `CODEAF_GITHUB_APP_SLUG` to retire old sign-ins at startup.
Organizations can still use their own App and private key.

Replacing the reader preserves a live operator session's renewed credentials.
A temporary GitHub refusal leaves the sign-in available for retry.

Hosted chats keep existing sign-in copies across App changes. They prefer
a live sign-in and can use the copy until it expires if renewal fails or
you sign out. Removing stored access stops the chat's Git requests.

Runner pulls allow approval-only jobs through while author permissions are
unresolved. Only steps that run for the job count. Pulls skip repeat listings
on an unchanged queue until the next permission retry. Queued jobs without GitHub access ask
their starter for access. If access expires during a run, the runner keeps
its lease to report results and spending. During a temporary renewal failure,
runners and approved GitHub actions keep using the member's current token
until it expires, even without a hosted copy.

If the process stops after GitHub rotates the reader's refresh token but before
the server saves it, reading stops. The operator signs in again to restore it.

---
kind: added
title: Organization owners connect GitHub by signing in through the shared Agent-Field App
pr: 9999
surface: [factory, engine, app, docs]
invalidates:
  - "A team needed its own GitHub App and private key or a host credential for Add repos. The owner's verified GitHub App sign-in now supplies renewable read access."
  - "An earlier OAuth sign-in could keep all-repository access after a switch to a GitHub App. People using the previous app now sign in again."
---

Install the shared App, choose repositories and sign in as the organization owner.
Add repos and setup list the installations' repositories the owner can open.
The server renews the grant after sign-out. Sources shows where to install the
App or change the selection and when the owner needs to sign in again.
Jobs renew their starter's access as they work. Organizations can still use
their own App and private key.

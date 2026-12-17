---
kind: fixed
title: A project guest can open the pages of the project they were invited to
pr: 3150
surface: [factory]
invalidates:
  - "A guest invited to one project was refused every page document of it (403 \"A guest reaches only the projects they were invited to.\" on /v1/docs), and presence and the feature list too; guests now reach /v1/docs, POST /v1/presence and GET /v1/features, each still answered through the item's own shares, so another project's page stays absent (404)."
---

A guest invited to a project couldn't open its pages: the guest route list let them read the project but not its page documents, so the desktop showed the project with pages that never loaded. Guests now reach page documents, presence and the feature list. Each answers only through the item's own shares, and a guest is never a member, so an organization-wide share still doesn't reach them. Organization routes (people, teams, live events) stay closed to guests.

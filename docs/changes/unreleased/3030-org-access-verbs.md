---
kind: changed
title: Organization roles grant comment and answer without edit, and the app wire carries member verbs
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: posting a comment on an organization task and answering its Ask both needed Edit. Is true now: a plain comment needs the Comment verb and an answer needs the Answer verb, so a role can grant either without Edit. A comment that starts a named agent's paid turn still needs Edit."
  - "Was true: `factory.org_grants` listed a parent's shares and grants on a child as `share` rows. Is true now: they are listed with `source: \"inherited\"`, an id that starts `inherited:` and the `resource` they come from."
---

`factory.org_resource {kind, id}` (hello `org_resource`) reads one resource
with `my_role` and `my_verbs`. A workstream answers `my_verbs`, and each of its
members carries `verbs`, `role_name` and `granted` across the app wire, so a
window can tell who may comment, answer or edit without a probe call.

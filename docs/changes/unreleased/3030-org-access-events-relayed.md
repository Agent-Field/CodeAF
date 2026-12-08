---
kind: fixed
title: A change of who may see a chat, file or agent, or of the access policy, reaches the desk at once
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: the engine relayed only team, workstream and canvas changes from an organization's server, so a window learned that a chat, a file or an agent was no longer shared, or that the access policy changed, only when it next read. Is true now: resource.changed and org.policy_changed arrive as factory.org_changed."
---

The engine follows an organization's event stream and relays its changes to
the desk as `factory.org_changed`. It now also relays `resource.changed` (who
may see a chat, a file or an agent changed; `id` is its id and `part` its
kind) and `org.policy_changed` (`id` is `"policy"`, `rev` the policy's rev).
A window drops what it kept of something the person may no longer see, such
as a notification's preview, without waiting for a refresh.

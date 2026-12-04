---
kind: added
title: A coding chat can be filed in a project as a link and listed with its chats
pr: 3030
surface: [engine]
invalidates:
  - "Was true: a hosted coding chat lived only in the Agents list and could not be associated with a project. Is true now: `POST /v1/hosted/sessions/{id}/project {project}` (`factory.org_hosted_file`, hello `org_coding_chat_project`) files it in a project and `GET` on the same path reads it, and the project's chat list carries `coding` rows for the coding chats the caller may view."
  - "Was true: the hosted chat's registry row was the only place it was associated with anything. Is true now: the project link is kept apart from the registry, so the chat's access, shares and sandbox do not change when it is filed. The link is the one record of a hosted chat's project: starting a chat with `?workstream=` and moving a hosted chat with `POST /v1/resources/session/{id}/move` write it under the same rule, and the hosted list's `workstream` and the resource's `parent` read it. Moves of other sessions are still refused."
---

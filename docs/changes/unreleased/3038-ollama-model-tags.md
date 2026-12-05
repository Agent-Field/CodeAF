---
kind: fixed
title: an Ollama model's own tag, such as flint:latest, can be chosen for a role
pr: 3038
surface: [chat, app, docs]
invalidates:
  - "Tier rows, crew pins and desktop task-model pins used to refuse suffixes other than low, medium or high as 'not a thinking level', with an existing exception for the crew's free-pool route suffix."
  - "Those writers now accept an eligible tag only on an Ollama-qualified ID that matches its model listing, keep the qualified ID as written for routing, send the bare name with its tag intact, and read saved tags back by their Ollama prefix without consulting the listing."
---

A saved local pin keeps its Ollama route and exact tag when a priced catalog
model shares its lineage. Route suffixes `:nitro` and `:floor` and mistyped
thinking levels still receive the existing refusal.

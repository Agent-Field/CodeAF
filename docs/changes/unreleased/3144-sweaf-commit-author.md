---
kind: added
title: A server-runner step hands its node the job's commit author with its git access
pr: 3144
surface: [factory]
invalidates: []
---

A step that runs on an AgentField node on the organization's server runner is handed `author_name` and `author_email` in its `git_access` input field, beside the job's doors. They name the job's person, the same identity the job's own steps commit under, and `codeaf` when the job has no person, so the node's commits are by the job's person rather than by its image's default Git configuration. A node that ignores the new fields behaves as before. The organization's SWE-AF image now pins SWE-AF af052ff (Agent-Field/SWE-AF#206), which reads the fields and commits as that person.

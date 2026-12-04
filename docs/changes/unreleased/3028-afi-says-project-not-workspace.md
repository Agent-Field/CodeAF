---
kind: changed
title: Afi says project, task and plan, never workspace, and connector copy names Afi
pr: 3028
surface: [chat, app]
invalidates:
  - "Was true: a workstream conversation's page never named the people's nouns, and the page footer introduced AGENTS.md and CLAUDE.md as files at the workspace root. Is true now: the page tells Afi the folder or repository is the project, a piece of work is a task and a group of tasks is a plan, forbids the word workspace in replies, and the footer says at the root of the project."
  - "Was true: Afi's prose lint allowed the word workspace. Is true now: voice.LintProse flags workspace or workspaces under V2, except as part of the product name Google Workspace."
  - "Was true: the featured connector copy said Agents read or search a service. Is true now: it says Afi reads or searches it."
---

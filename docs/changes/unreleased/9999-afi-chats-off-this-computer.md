---
kind: fixed
title: Afi's conversations in the desktop app never reach this computer's files or folders
pr: 9999
surface: [app, engine, docs]
invalidates:
  - "Was true: an Afi conversation in the desktop app (the Afi panel on a task or a project, and a task's private chat) opened in the home folder with the whole toolbelt, so asked about a project's document it could run find over the home folder, and macOS then asked the person for Desktop, Documents, Downloads, Google Drive, network volumes and Music. Is true: agents.create takes app_tools_only (hello agents.create.app_tools_only); such an agent, and any private task chat, opens with the app's own tools and none of the engine's at every open, and its system prompt says it cannot reach this computer."
  - "Was true: a model could find codeaf's own data folder and the working directory named on an Afi conversation's system prompt. Is true: an app-tools-only conversation's prompt names neither."
---

The desktop app marks its Afi conversations app-tools-only when it creates
them. The engine keeps the mark by agent id, so a conversation reopened after a
restart is still off this computer. Such a conversation has no shell, no file or
folder tool, no web fetch and nothing that runs here, and nothing armed later
adds one: an account connected from the app, a folder's verbs and a loaded group
stay off, and only a crew manager's team verbs arrive. It reads a project's
files through the app's tools, and a person's own file reaches it only as an
attachment. An organization chat refuses the word, because it never had this
computer. A regression test now holds that the person's Stop ends a turn whose
command ignores polite signals and is frozen behind something outside it, at
once, and leaves nothing of that command's process group running.

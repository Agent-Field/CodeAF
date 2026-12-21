---
kind: changed
title: Tasks are shared, reviewed and handed on; projects reopen; Afi's app chats stay off this computer
pr: 3170
surface: [app, engine, chat, docs]
invalidates:
  - "Was true: an Afi conversation in the desktop app (the Afi panel on a task or a project, and a task's private chat) opened in the home folder with the whole toolbelt, so asked about a project's document it could run find over the home folder, and macOS then asked the person for Desktop, Documents, Downloads, Google Drive, network volumes and Music. Is true: agents.create takes app_tools_only (hello agents.create.app_tools_only); such an agent, and any private task chat, opens with the app's own tools and none of the engine's at every open, and its system prompt says it cannot reach this computer."
  - "Was true: a model could find codeaf's own data folder and the working directory named on an Afi conversation's system prompt. Is true: an app-tools-only conversation's prompt names neither, its chat page included, and it is told of no attached place and shown only the person's own memory lines."
  - "Was true: an app-tools-only conversation could still reach this computer through its other doors: the route judge or a moved reply started a task worker with the whole belt, a hand-over moved its turn into one, a member its crew manager started had the whole belt, and an Afi conversation made before the mark kept the whole belt. Is true: it starts no task, quick task or hand-over (a move is refused with the reason), every agent it makes and every member its manager starts is marked, and agents.set_app_tools_only (hello agents.set_app_tools_only) marks an older one and opens it again with the app's tools alone."
  - "Was true: a file attached in an app-tools-only conversation was sent to the model as its absolute path, which it had no tool to read. Is true: it is sent the file's words (a paste's bound, saying when cut) under its plain name, a picture as the picture, and anything else as a note that it cannot be read here."
  - "Was true: the home Afi, the desktop's Afi tab, opened with the whole toolbelt, so it could run a shell, read and write files and folders, and start a task, a quick task or a crew member that did the same on this computer. Is true: agents.create and crews.root.start take off_computer, and agents.set_off_computer marks an older agent (hello agents.off_computer); such an agent keeps the app's tools, the person's connected accounts, the web, memory and its crew verbs, and has no shell, no file or folder tool and nothing that runs a program here, at every open. It starts no task, quick task or hand-over, every agent it starts carries the mark, a custom MCP server started from a command here is not offered to it, its prompt names no folder, and agent rows say off_computer of it."
  - "Was true: an agent kept off this computer (the home Afi, an Afi conversation on a task, anything either starts) could message, answer, post to, hand a question or conflict to, or read the conversation of a crew member the person started themselves, which has the whole belt, and so have work done on this computer at one remove. Is true: each such delivery and read waits for the person's approval on a permission card carrying crew_reach (who, in which crew, the exact words), with Approve and Deny only; nothing is remembered, a no sends nothing and the agent is told plainly, a delivery whose audience changed while the person decided is not sent, and its own questions go to the person instead of such a manager. Members it starts carry its mark and are messaged freely."
  - "Was true: a crew manager kept off this computer could list every saved conversation with its journal's path, search them by their folders, and add one the person started, which can use this computer, to its crew. Is true: its team_add lists and adds only saved conversations kept off this computer, by id and title, never by a path, and its query reads titles; a conversation that can use this computer joins its crew only when the person adds it in the app."
  - "Was true: the app joined a conversation another codeaf window held, keeping that window's belt, even for an agent the app keeps off this computer, and then said it was kept off. Is true: such an agent is opened in the engine's own process or refused with conflict while another window holds it, and the marks a held conversation was opened under count only for an open the engine built."
  - "Was true: an app-tools-only mark that could not be read opened the agent as an ordinary one. Is true: the open is refused, and agent rows say app_tools_only only of an agent whose mark was read."
  - "Was true: handing a task to someone made them its owner, and whoever looked after the workstream lost its order, due date and milestone. Is true: a task's doer can be a person without changing its owner, and whoever looks after the workstream keeps those and may mark it done for someone with a required reason (feature org_task_stewards)."
  - "Was true: only a task's owner or an organization operator who governed its workstream could give it a new owner. Is true: its owner or whoever looks after the workstream (its steward, whoever may change its people and rules, or such an operator) can."
  - "Was true: in a shared project Afi's done finished a task at once. Is true: it waits for the owner's Accept, Send back or Take it over (feature org_task_review), except a standing order's runs, which are never reviewed; while the review is open a done, a new doer, clearing the review and another question in its place are all refused, and a done that carries a question is refused everywhere."
  - "Was true: a task's run took the from_task Afi named, so it could file a document as another task's result or rewrite another task's document. Is true: a run files every document for its own task and rewrites only its own task's documents and the ones its brief names."
  - "Was true: a new organization chat run on this computer started in the app's work folder. Is true: it runs in the project folder its first send names (hello org_chat_local_workspace), never the home folder, a disk's root or a system folder, and a chat whose folder is gone answers folder_missing."
  - "Was true: a subtask started with no Waits on and a run after a parent read nothing its subtasks made. Is true: a subtask starts with its parent's Waits on and words, and a run after the parent reads its subtasks' work and what they worked from."
  - "Was true: an organization project marked done could not be reopened. Is true: factory.org_workstream_reopen (feature org_workstream_reopen) puts it back to the stage it left, for whoever may mark it done."
---
Tasks in shared projects can be done by someone other than their owner, are
reviewed before they count as done, and hand their work on to what waits on
them, subtasks included. Projects marked done can be reopened. Organization
chats can be deleted, and local task chats run in a chosen folder.

The server and the engine both say `org_task_review` and `org_task_stewards`,
so a desk draws a review and offers a steward's controls only where both do.
A person's task finished again hands on the comments as they stand then. A
deleted chat whose folder could not be removed is still deleted, and the next
start clears what an interrupted deletion left. A message queued behind a turn
approved on a quote runs on its own, never under that turn's approval. A chat
whose agent is someone else's runs only on the server, since its instructions
stay there.

The desktop app marks its Afi conversations app-tools-only when it creates
them. The engine keeps the mark by agent id, so a conversation reopened after a
restart is still off this computer. Such a conversation has no shell, no file or
folder tool, no web fetch and nothing that runs here, and nothing armed later
adds one: an account connected from the app, a folder's verbs and a loaded group
stay off, and only a crew manager's team verbs arrive. It reads a project's
files through the app's tools, and a person's own file reaches it only as an
attachment, sent as the file's words and never as its path. It starts no task
or hand-over, everything it makes and every member its crew manager starts is
marked too, and a conversation made before the mark is marked with
agents.set_app_tools_only, which the desktop asks for before reusing one. A mark
that cannot be read opens nothing. An organization chat refuses the word,
because it never had this computer.

The home Afi, in the desktop's Afi tab, is kept off this computer too, with a
wider belt: the app's tools, the person's connected accounts (Gmail and the
rest), the web search and page reader, memory and its crew verbs. The desktop
makes it with off_computer and marks an older one with agents.set_off_computer
before its next send. Work that needs this computer's files goes through a
Factory job or a task in the project that holds them. Its words reach a crew
the person started themselves, which can use this computer, only after the
person approves each one on a card that names the member, its crew and the
exact words; reading such a member's conversation asks the same way. Crews it
starts itself are kept off this computer too and need no approval. A regression test now holds that the person's Stop ends a turn whose
command ignores polite signals and is frozen behind something outside it, at
once, and leaves nothing of that command's process group running.

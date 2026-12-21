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
  - "Was true: a conversation kept off this computer, by either mark, could still start work here through its other doors: session.actions offered task.start and program.start and session.act ran them, and /task (with an effort, on a paired computer or over a workspace set), a program, a planner run, a saved harness its words matched or a person picked, a command run again, and a run or task carried on, done again, released, recovered or brought here each started a worker with a shell and the file tools in a folder here. Is true: each of those doors refuses it with words saying to start the work as a task in the project that holds its files; session.actions shows task.start and program.start unavailable with those words and session.act refuses them before claiming anything; processes.actions shows a command's rerun unavailable (unsupported); and it opens with no saved harness, sub-harness or program, so no harness is offered to it."
  - "Was true: an app-tools-only mark that could not be read opened the agent as an ordinary one. Is true: the open is refused, and agent rows say app_tools_only only of an agent whose mark was read."
  - "Was true: a crew's wake opened a conversation nothing held through the folder's session host with no launch, so an agent kept off this computer (the home Afi let go when the app quit or sat idle, a kept member nothing held) ran its woken turn with the whole belt. Is true: that door never opens an agent the app's state file keeps off this computer, or one whose marks cannot be read; the traffic waits, and the agent reads it when the app opens it."
  - "Was true: agents.set_off_computer or agents.set_app_tools_only answered busy with the mark kept, and from then on the agent's rows and opens said it was kept while the conversation the engine held kept its whole belt, crews read it as kept, and nothing opened it again. Is true: until it is opened again its rows and opens say the belt it has and a kept crew asks before its words reach it; it is opened again with its marks when its reply ends, and before any turn the app starts on it."
  - "Was true: a question an agent kept off this computer asked the person still reached its crew's manager that can use this computer, in the waiting event that woke it. Is true: that manager's waiting event says only that the member is waiting on the person."
  - "Was true: a crew manager kept off this computer could make a sub-team that moved in a member that can use this computer, whose room note carried the brief's first line, with no approval. Is true: that team_start waits for the person's approval on a permission card carrying crew_reach (kind note, the note's words); a no makes no team."
  - "Was true: use_service with an id nobody has listed every account to an agent kept off this computer, a custom MCP server started from a command here included. Is true: it lists only the accounts that agent may reach."
  - "Was true: an answer written to a session folder's answers file could approve a crew card, so anything that could write that folder could let a kept agent's words reach a member that can use this computer. Is true: a crew card is answered only through the surface that shows it."
  - "Was true: an answers-file line with a crew card's id still approved it when it carried any ref or named another kind. Is true: no answers-file line settles a crew card, whatever kind, ref or sender it names."
  - "Was true: when a crew manager kept off this computer made a sub-team, the line its old team read named the new team, so the name the kept model chose reached members that stayed and can use this computer with no card, and a team's name had no length limit. Is true: that line says the member moved to a new team, the card for moving in a member that can use this computer shows the new team's name, team_start refuses a name over 60 characters, and move lines cut a longer name."
  - "Was true: agents.set_off_computer and agents.set_app_tools_only on an agent another codeaf window or host held answered as kept, and its rows and a kept crew read it as kept while that window ran it with the whole belt, so a kept agent's words reached it with no card; the same held after the app let it go to open it again and that open was refused. Is true: they answer conflict with the mark kept, and while another window holds it its rows say the belt it has and a kept crew asks first."
  - "Was true: an agent marked while it answered was opened again at its reply's end even while a task, quick task or process it waited on still ran or an adopted steer was about to run, a turn that started while the app waited for readers was cut, a compaction's end did not open it again, and a queued message was dropped when that reopen was refused. Is true: it stays held until that work, steer or compaction ends and is opened again then, and its queue waits for it."
  - "Was true: the team-resume door opened headless a private task chat the app knew only by its title, and a conversation outside this codeaf home when this home kept no app state file. Is true: it refuses both."
  - "Was true: handing a task to someone made them its owner, and whoever looked after the workstream lost its order, due date and milestone. Is true: a task's doer can be a person without changing its owner, and whoever looks after the workstream keeps those and may mark it done for someone with a required reason (feature org_task_stewards)."
  - "Was true: only a task's owner or an organization operator who governed its workstream could give it a new owner. Is true: its owner or whoever looks after the workstream (its steward, whoever may change its people and rules, or such an operator) can."
  - "Was true: in a shared project Afi's done finished a task at once. Is true: it waits for the owner's Accept, Send back or Take it over (feature org_task_review), except a run of a standing order the server runs, or of an order a person's desk runs that the task's owner made, which are never reviewed; while the review is open a done, a new doer, clearing the review, another question in its place, a new owner from anyone but the owner (or Everyone from them) and any other change of state but won't do are all refused, and a done that carries a question is refused everywhere."
  - "Was true: an Ask sent to a task kept the then and by its sender gave, so anyone who edits could raise one whose answer, by whoever it named, made someone else's task done and released what waits on it, and could say someone else had raised it. Is true: who raised an Ask, where its answer leaves the task and the decision it goes against are the server's, and an Ask a person or a bot sends may not take the id of one of the server's own questions."
  - "Was true: where a project reviewed Afi's work, anyone who edits, or their bot, could mark the owner's Afi task done before it reached review, from running, up next, stopped, failed or waiting on the owner's answer, skipping the review and closing that question unanswered. Is true: only the task's owner marks it done; anyone else is refused 403 (Afi's work on this task goes to its owner for review, so only they mark it done)."
  - "Was true: whoever looked after a project could hand the owner's review to themselves with ask_hand and accept Afi's work. Is true: only the task's owner hands their review to someone else; anyone else may only give it back to the owner, and is refused 403 otherwise."
  - "Was true: a review answered in words alone, with no option, answered nothing in it, yet the task ran again and Afi restarted with no Sent back line, even while another question was open. Is true: it is refused 422; a review is answered Accept, Send back with words, or Take it over, and the desk offers no Reply on a review."
  - "Was true: anyone who edits could send one of the server's own questions again with its id (a can't-do, limit or file question on someone else's task) and change its title, options, kind or reversible, or back-date its asked_at past the stand-in's wait. Is true: the same id sent again keeps the stored question and takes only later_until, a new question is asked when the server receives it whatever asked_at it carries, and on a run of a standing order the server runs its order: question is the server's too (a desk that runs its own order still asks it)."
  - "Was true: the owner's Take it back on Afi's work waiting for their review cleared the review unanswered. Is true: it is recorded as their Take it over answer to the review, in the thread as Take it over is."
  - "Was true: whoever looked after a project could make themselves the owner of a task in review, by the owner patch or a transfer, or make it Everyone's, and then accept Afi's work themselves, or let anyone who edits accept it. Is true: while the review is open only the task's owner gives it a new owner, and only to one person; anyone else is refused 403 (this work waits for its owner's review: only they hand the task to someone else)."
  - "Was true: whoever looked after a project could move a task in review out with a place transfer and accept it back edited to done with no review, or move in a document that said the owner's Afi work was done. Is true: a task in review, or one a server question waits on, is not released (403); a moved-in task that says the owner's Afi work is done, or is done once a question is answered, is refused 403 to anyone but its owner where the project reviews Afi's work; and every question on a moved-in task is asked when it arrives."
  - "Was true: where a project reviewed Afi's work, whoever looked after it could make themselves the doer of the owner's Afi task and then tick it, so the owner never accepted Afi's work. Is true: only the task's owner changes its doer away from Afi there; anyone else is refused 403, and may still say Won't do."
  - "Was true: anyone who edits could clear one of the server's own questions (a can't-do, file or limit question) with ask null, leaving the task waiting on nothing, or put a look-alike with a new id in its place whose answer set the task running. Is true: only the task's owner, or the server's own agent, clears or replaces it; anyone else is refused 403."
  - "Was true: a task that said it came from an order was never reviewed, so anyone who edits could make Afi's task for someone else with came_from order and skip its owner's review. Is true: a client may not name one of the server's orders (422), and a desk order's run skips the review only when the task's owner made it."
  - "Was true: the owner's Take it back on Afi's work, with a person's question still open and no review, left the question's answer setting the owner's own task running with nothing behind it. Is true: once it is answered the task waits in Up next, as their checkbox."
  - "Was true: a task's run took the from_task Afi named, so it could file a document as another task's result or rewrite another task's document. Is true: a run files every document for its own task and rewrites only its own task's documents and the ones its brief names."
  - "Was true: a new organization chat run on this computer started in the app's work folder. Is true: it runs in the project folder its first send names (hello org_chat_local_workspace), never the home folder, a disk's root, a disk mounted on a folder, a folder that holds the home folder or a system folder; a first send that names none, as an older desk's does, runs in the folder a newer desk proposes for the chat's project (WorkAF/Projects/Project-… in the home folder, made private if missing); and a chat whose folder is gone answers folder_missing."
  - "Was true: a subtask started with no Waits on and a run after a parent read nothing its subtasks made. Is true: a subtask starts with its parent's Waits on and words, and a run after the parent reads its subtasks' work and what they worked from."
  - "Was true: an organization project marked done could not be reopened. Is true: factory.org_workstream_reopen (feature org_workstream_reopen) puts it back to the stage it left, for whoever may mark it done."
---
Tasks in shared projects can be done by someone other than their owner, are
reviewed before they count as done, and hand their work on to what waits on
them, subtasks included. Projects marked done can be reopened. Organization
chats can be deleted, and local task chats run in a chosen folder; one started
from an older desk, which chooses none, runs in its project's own folder under
WorkAF/Projects in the home folder, the one a newer desk would propose. A
folder that holds far more than one project, such as a disk or a folder the
home folder is in, is refused.

The server and the engine both say `org_task_review` and `org_task_stewards`,
so a desk draws a review and offers a steward's controls only where both do.
A task in review keeps waiting on it: it is not stopped or restarted until the
review is answered, though Won't do still closes it. Who raised a question,
when, and what its answer does to the task are the server's to say, so a question someone
adds cannot mark another person's task done, and the server's own questions are
only put off, never rewritten. Only the owner marks reviewed Afi work done,
hands their review on, takes it back, which answers the review as Take it
over, or hands the task on while it waits, and only they take reviewed Afi
work off Afi; a review is answered by one of its three answers, never by words
alone. A task in review does not move to another place, and a task moved in
does not arrive done on the owner's Afi work from anyone else.
A person's task finished again hands on the comments as they stand then. A
deleted chat whose folder could not be removed is still deleted, and the next
start clears what an interrupted deletion left. A message queued behind a turn
approved on a quote runs on its own, never under that turn's approval. A chat
whose agent is someone else's runs only on the server, since its instructions
stay there, and one whose agent was deleted says so and asks for a new chat.

The desktop app marks its Afi conversations app-tools-only when it creates
them. The engine keeps the mark by agent id, so a conversation reopened after a
restart is still off this computer. Such a conversation has no shell, no file or
folder tool, no web fetch and nothing that runs here, and nothing armed later
adds one: an account connected from the app, a folder's verbs and a loaded group
stay off, and only a crew manager's team verbs arrive. It reads a project's
files through the app's tools, and a person's own file reaches it only as an
attachment, sent as the file's words and never as its path. It starts no task,
program, saved harness or hand-over by any door, and runs no command again
(session.actions shows task.start and program.start unavailable and says why);
everything it makes and every member its crew manager starts is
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

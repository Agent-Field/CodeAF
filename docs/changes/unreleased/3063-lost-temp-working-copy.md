---
kind: fixed
title: A conversation is told when a working copy it kept in a temporary folder was cleared
pr: 3063
surface: [engine, chat, app]
invalidates:
  - "Was true: an agent that cloned a repository into /tmp and came back days later found the clone half gone in the middle of its run, and blamed the app's quit. Is true now: the person's next turn opens on a note naming each temporary folder the conversation used as a git checkout that is gone or has lost its .git, saying the operating system clears temporary folders and to make a fresh copy in the working directory."
---

The W8 report ("quitting the app may wipe a task's working copy") was a clone
the agent made in /tmp/codeaf1066 fifteen days before it was asked about the
task again. macOS clears /tmp itself (files nobody has read for three days, and
everything at a restart); codeaf never removed it, and quitting the app does not
touch a conversation's folders. The note reads only the conversation's own shell
commands, their answers and the disk, names each folder once per engine process
(counted only once the turn naming it is accepted, so a turn the spending limit
refuses leaves the note for the next), reads only the messages added since the
last turn, and costs nothing in a conversation that never used a temporary
folder. A copy the conversation removed itself is not named, a folder where git
answered "not a git repository" never was a checkout and is not named, and a
folder that only held a clone (`cd /tmp/work && git clone … repo`) is watched as
the clone inside it.

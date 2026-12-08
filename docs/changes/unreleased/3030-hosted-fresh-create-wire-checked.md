---
kind: fixed
title: A new hosted chat's first message never goes over a wire an ordinary open attached unchecked
pr: 3030
surface: [engine, app]
invalidates:
  - "Was true: `agents.create` with `org` sent a new chat's first message over any wire already open to the chat. The server lists a chat as soon as it makes it, so an ordinary open could attach before the create's answer arrived: that wire had no hold on the first message's project, and could be on a sign-in changed to another account after the create's own check. The first message then ran outside the project if the chat moved, or went as the other account. Is true now: a fresh create's first message passes the same check as a resumed start's, under the chat's lock. An open wire is used only where its sign-in is the start's account (`caller`) and it holds the message to the project asked for; otherwise it is let go and a wire with both is opened from the create's own answer. A chat moved before the send is sent nothing (`detail {reason: \"chat_made\", misplaced: true}`). Another account is refused with `detail {reason: \"caller_changed\"}`, and nothing is sent. A refreshed sign-in for the same account sends the message once."
  - "Was true: a resumed start from a window that names no `caller` went out with whatever sign-in was held when its wire opened, even one changed during the try. Is true now: such a start is held to the one sign-in it began with, as a fresh create already was. A sign-in changed during the try is refused with `The sign-in to … changed. Try again.`, naming the chat, and nothing is sent."
---

Every first message of a hosted chat, fresh or resumed, now reaches its wire through one gate.

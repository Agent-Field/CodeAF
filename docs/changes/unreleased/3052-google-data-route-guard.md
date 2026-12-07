---
kind: added
title: Gmail and Calendar data stays on routes that do not train on it
pr: 3052
surface: [chat, engine, app, docs]
invalidates:
  - "The Gmail and Calendar tools were offered on every model route; they are now offered only on OpenRouter or a model on your own computer or private network."
  - "A chat could carry Gmail or Calendar content to any model after a switch; a chat that holds that content now refuses to continue on any other route."
  - "The Afi brain read Gmail and Calendar whatever model it was bound to; it now pauses and says so unless that model is on OpenRouter or on your own computer."
---

The engine checks the model route in code. Gmail and Calendar tools are
offered only on OpenRouter, Ollama that is not the hosted service, or a custom
endpoint at localhost or a private-network address. A chat that has received a
result from one of them is marked, the mark survives restart, resume and a copy
of the journal, and the chat is refused before anything is sent on any other
route. Such a chat keeps no memories, and Afi's status carries an `idle` reason
while mail triage is on and its route is not eligible.

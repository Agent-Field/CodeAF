---
kind: changed
title: Google sign-in asks to read and send Gmail, not to change it
pr: 3049
surface: [engine, app, docs]
invalidates:
  - "The Google sign-in asked for gmail.modify and the calendar.events permission; it now asks for exactly gmail.readonly, gmail.send and calendar.events."
  - "The Google permission preview read 'Read, change and send your Gmail'; it now lists 'Read your Gmail' and 'Send email as you' as two lines."
---

Every Gmail call the engine makes is a read or the one send, so the wider
gmail.modify permission was never used. A connection made earlier under
gmail.modify is read as already covering reading and sending, so it stays
connected and nobody is sent back through the sign-in. Reading and sending
together do not cover gmail.modify.

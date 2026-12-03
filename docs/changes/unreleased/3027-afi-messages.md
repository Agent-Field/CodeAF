---
kind: added
pr: 3027
title: Afi's conversations carry thread replies, quotes and emoji reactions
surface: [app, engine, docs]
invalidates: []
---
Hello `afi.messages` adds replies, threads and reactions on Afi's home chat and channels. Afi answers a thread reply
when its root is Afi's or the reply mentions @afi, and answers every channel post; both count against the daily limit.
A reaction on an Afi message is kept as a typed act, and its meaning (seeded 👍 and ✅ confirm, 👎 less, editable)
teaches the way an answer or a dismissal does. Steers of an agent channel join its messages. `afi.messages.changed`
announces every write.

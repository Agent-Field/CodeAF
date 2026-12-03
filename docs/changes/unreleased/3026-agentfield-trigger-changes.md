---
kind: added
title: Afi can draft an edit or removal for an existing AgentField trigger
pr: 3026
surface: [app, engine]
invalidates:
  - "Afi could add an AgentField trigger but could not edit or remove one. The signed-in Factory operator can review an event filter change, an on/off change, or a removal for a UI-managed intake trigger. The engine checks the reviewed version before sending the write to AgentField."
---

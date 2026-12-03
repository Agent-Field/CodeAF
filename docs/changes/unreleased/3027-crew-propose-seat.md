---
kind: added
title: Crew proposals seat the saved roles a person names, and an app conversation can raise one
pr: 3027
surface: [engine, app]
invalidates:
  - "crews.propose only asked the conversation's model for a crew, so /helpers seat @product, @design and @marketing produced a crew of the model's choosing. crews.propose now takes seat (saved role names or @handles) and goal; a seated proposal is built from those saved roles with no model asked and arrives as the same crew_proposal card. Unknown roles are refused by name. Hello feature crews.propose.seat."
  - "An app conversation had no way to form a crew and pointed people to a Teams menu the app does not have. Every app conversation now carries the engine's crew_propose tool (set codeaf.crew) while an app is connected; it raises the proposal card and makes nothing until the person presses Start."
---

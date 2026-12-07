---
kind: added
pr: 3013
title: Create projects, form crews and keep agents from organization chats
surface: [app, factory, engine]
invalidates:
  - "Organization chats could be created and moved, but did not have a route to create a project or crew from the chat. Chat owners can now make a project or bring in a helper from their chat."
  - "A crew doer used the legacy named-agent shape. Crew-aware clients can now use the crew kind and crew_id, while existing app clients still receive the named-agent shape."
---
A project chat owner can switch the chat to Always on with a name and instructions and keep their existing conversation. Chats keep their existing access rules. Tasks still have a separate owner.

Opening My space keeps it out of project destination menus.

---
kind: added
title: An organization's Library, added to by a person and read by everyone and every server chat
pr: 2751
surface: [factory, engine]
invalidates:
  - "An organization had no Library: the Library was Personal only and absent from an organization window, and the manual said so. An organization now keeps one on its server (factory.org_library, hello word org_library) that everyone in it reads."
  - "Nothing could put a page into a shared Library. A person adds one with Add to Library (factory.org_library_add); nothing else does, and the organization's Library learns nothing from chats."
  - "A chat on an organization's server could not look anything up beyond its workstream. Every one now carries the read-only org_library tool."
  - "The manual said nobody else in a workstream sees your chat there. By v2 ruling C10, its name, its state and how many tasks it has are seen by everyone in the workstream; what is said in it never is. workstream-chats-and-tools has a who-sees-what table. Chats in My space stay wholly private, names included."
  - "A page could reach the organization's Library only from a workstream file. The Library home's Add files (v2 J5) takes text and Markdown files from your computer as pages."
  - "An organization's Library list was flat. Each factory.org_library page now carries folder (collection, then topic), links (how many other pages it links to), has_conflict, review_pending and needs_editorial_update, always false as the Library learns nothing; the list carries collections[] ({id, title, pages}) and pending, always 0. factory.org_library_add and factory.org_library_set take folder; set with an empty one files a page nowhere."
  - "A Personal Library page head carried no link count. KnowledgeHead now carries links."
---

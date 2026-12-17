---
kind: fixed
title: File shortcuts omit targets from projects or canvases the viewer cannot see
pr: 3151
surface: [factory]
invalidates:
  - "Listing a workstream's files returned file shortcuts with their stored target file name and target project and file ids even when the viewer could not see the target project. Listings and direct file operations now omit or refuse shortcuts whose target project or target canvas the viewer cannot view."
---

Workstream file reads now re-check each shortcut's target project and backing canvas for the current viewer, matching how canvas files and restricted pages are hidden, and refuse direct mutations on hidden shortcuts as 404.

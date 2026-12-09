---
kind: changed
title: Project pages follow each role's verbs, carry an editor format and take a commenter's suggestions
pr: 3063
surface: [factory, app]
invalidates:
  - "Was true: commenting, replying and resolving on an organization page needed the edit verb, so a person who could only comment was refused (403). Is true now: where hello and the server's features both say org_page_comment_verb, comment or edit is enough to comment and reply, and the thread's starter with comment, or anyone with edit, may resolve or reopen it. A reply to a resolved thread reopens it, so it asks the same (403 otherwise)."
  - "Was true: anyone with edit on a project could rename it. Is true now: where hello and the server's features both say org_rename_manage, a name that differs from the one kept needs manage (403 otherwise), while purpose, appearance and the rest still need edit."
  - "Was true: only the project's agent could keep a suggested edit on a page. Is true now: where both say org_page_suggest_comment, factory.org_workstream_page_suggest lets a person with comment or edit keep one; Keep and Drop still take edit, and its author may withdraw it with comment."
  - "Was true: an organization page had no format, so an older desk's editor could strip blocks it did not know and its binding sent that deletion to everyone. Is true now: where both say org_page_format, each page carries format (1, or 2 with the rich blocks), raised by factory.org_workstream_page_format before rich text is sent; a write declared below the page's format is refused with reason page_format, and such a read answers can_edit false. Before a page is live, a read or seed declared below what its Markdown holds (bold, a table, a callout and the like) is read-only or refused the same way."
---

Each change comes with its own feature word, so an older desk or server keeps the
old behaviour.

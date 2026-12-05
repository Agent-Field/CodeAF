---
kind: fixed
title: an Ollama model's own tag, such as flint:latest, can be chosen for a role
pr: 3038
surface: [chat, app, docs]
invalidates:
  - "Was true: any suffix after the last colon of a model on a tier row, crew pin or task-model pin that was not low, medium or high was refused as 'not a thinking level', so an Ollama model listed as flint:latest or qwen3:8b could not be chosen for any role. Is true now: a tag that Ollama lists for its own model, written with the connection prefix (ollama/flint:latest), is accepted, saved and sent as written, and a saved tag is read back on the prefix alone."
  - "Was true: the model-suffix refusal covered every suffix but the three levels, with no exception. Is true now: the only exception is a tag on a connected local provider's own prefix that the provider lists; route suffixes such as :nitro and :free, a bare flint:latest, a tag Ollama does not list, and a mistyped level are refused in the same words as before."
---

The tag is kept because the connected local provider owns its ids, not because of
the shape of the suffix, so no other id is read differently. For a local tagged id
the crew's routing no longer reads the catalog's lineage, so the id is never
replaced by a catalog model of a similar name.

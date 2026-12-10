---
kind: fixed
title: a flat model listing keeps every chat model it publishes
pr: 3066
surface: [engine, chat]
invalidates:
  - "Was true: a custom OpenAI-compatible listing whose rows carried boolean `reasoning` lost every such row whole — Kenari's 102 models showed 24, and four Qwen chat models showed one. Is true now: the catalog wire tolerates both published spellings field by field (reasoning object or boolean, nested or flat modalities, string or numeric prices, `supported_parameters` or a published `tool_call`), so a drifted field costs the field and never the row; a foreign-currency tariff reads price-unknown rather than as a mis-scaled USD figure; and the chat law reads a published `endpoints` list before modality inference, silence included. OpenRouter rows parse exactly as before."
  - "Was true: no `.env` file entered the process, so a key kept beside a project reached nothing. Is true now: startup fills unset variables from the working directory's `.env` and then the profile's, never overwriting what the operating system provided, and a kenari.id default endpoint reads KENARI_API_KEY first. A variable the shell set still outranks both files."
---

Every row in a flat listing carried `reasoning: true` where the catalog
expected OpenRouter's reasoning object, so 78 chat models were skipped and the
picker showed the 24 media rows that happened to carry no reasoning field.
The wire now reads both spellings per field, keeps `endpoints` and a published
`tool_call` on the row, prices nothing it cannot read, and lets the picker's
and the crew's chat laws read the provider's own `chat` classification first.

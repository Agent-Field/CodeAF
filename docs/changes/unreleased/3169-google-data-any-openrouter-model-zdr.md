---
kind: changed
title: Gmail and Calendar data may use any OpenRouter model, but only with zero data retention
pr: 3169
surface: [chat, engine, app]
invalidates:
  - "A chat holding Gmail or Calendar data continued on OpenRouter only with anthropic/claude-, openai/gpt- or google/gemini- models (#3147). It now continues on any OpenRouter model, DeepSeek included, because every such request must carry zdr: true and data_collection: deny."
  - "A Google-data request to OpenRouter whose body could not take zdr: true was still sent without it. It is now refused before sending, and the turn ends with a sentence saying so."
  - "A document read holding Google data could use OpenRouter's cloudflare-ai or mistral-ocr parser plugins, which zero data retention does not cover. It now uses only the local and native rungs."
---

OpenRouter routes a zdr request only to endpoints that keep no copy of it (or,
unless the account is set to ZDR only, keep it only to detect abuse), and
refuses a model with no such endpoint. Direct providers still never get Google
data, and local routes are unchanged. The refusal lines name zero data
retention instead of model families.

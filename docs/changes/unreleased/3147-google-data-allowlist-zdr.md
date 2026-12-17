---
kind: changed
title: Gmail and Calendar data goes only to Claude, GPT or Gemini on OpenRouter, on Zero Data Retention endpoints
pr: 3147
surface: [chat, engine, app]
invalidates:
  - "A chat holding Gmail or Calendar data could continue on any OpenRouter model, including DeepSeek, Qwen and openrouter/auto. On OpenRouter it now continues only on anthropic/claude-, openai/gpt- (not gpt-oss) or google/gemini- models; local routes still accept any model."
  - "OpenRouter requests carrying Google data sent only data_collection: deny. They now also send zdr: true, so OpenRouter routes them only to Zero Data Retention endpoints."
  - "Model fallbacks and health substitutions could move a chat holding Google data to any model. They now skip disallowed models, and the turn stops with the refusal when no allowed model is left."
---

Google's Limited Use review asked for this. The same rule covers Google tools,
background helpers, crew seats, standing judgments, documents, media and Afi
mail triage. The refusal lines now name the allowed models.

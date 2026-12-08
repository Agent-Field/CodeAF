---
kind: added
title: AI/ML API is a model provider, a pinnable paid search back end and a catalog tool server
pr: 3070
surface: [chat, engine, docs]
invalidates:
  - "Was true: the account census was 130 services, 31 of them browser, with 28 tool servers. Is true now: 131 services, 32 browser, 29 tool servers (AI/ML API added)."
  - "Was true: a provider listing was offered whole, whatever each row's endpoint. Is true now: a row whose type names an endpoint as <api>/<endpoint> is offered only when it is openai/chat-completions."
---

`codeaf connect aimlapi` takes an AI/ML API key (`AIMLAPI_API_KEY`) for
`https://api.aimlapi.com/v1`; its models read `aimlapi/<vendor>/<model>` and a
profile whose only provider is AI/ML API lands on `google/gemini-3.8-flash`.
Profiles with OpenRouter or another provider keep their defaults.

`search.provider = aimlapi` sends search and page reads to the AI/ML API
Toolbox with the same key. Each run is paid, so a key alone never selects it.

The AI/ML API tool server (`https://mcp.aimlapi.com/mcp`) signs in in the
browser like the other tool servers. Model lookups and account checks are free;
tool runs, chat, generation and embeddings are billed to the AI/ML API account.

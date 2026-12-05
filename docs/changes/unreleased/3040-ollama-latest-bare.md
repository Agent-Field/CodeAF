---
kind: fixed
title: An Ollama model reported as name:latest can be selected, listed by its bare name
pr: 3040
surface: [chat, engine, app, docs]
invalidates:
  - A model that Ollama reported as `name:latest` could not be chosen on any tier row in Settings or `/crew`, because the colon suffix was read as an unknown thinking level; it now lists, saves and sends as `ollama/name`.
  - The status line and the pickers spelled an Ollama model with its `:latest` tag, such as `ollama/llama3.2:latest`; they now show `ollama/llama3.2`, and a chat saved under the old spelling still resolves to the same listed model.
---

Ollama's model list names a model pulled as `flint` as `flint:latest`, and Ollama answers a bare `flint` with that same model. codeaf now drops the terminal `:latest` from an Ollama connection's list, in one place, so every reader agrees. Other tags such as `qwen3:8b` still read as a thinking level on a tier row, the `/crew` panel still offers no Ollama model (pin one with `/crew pin worker ollama/name`), and a Custom connection pointed at an Ollama address keeps the ids its server reports.

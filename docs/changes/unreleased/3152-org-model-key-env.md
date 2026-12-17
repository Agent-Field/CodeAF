---
kind: fixed
title: An org server whose model key is only in its environment now pays for its own AI features
pr: 3152
surface: [factory]
invalidates:
  - "The org server's own AI features (Afi briefs, asks and planning, workstream agents, library recall, organize suggest, follow summaries, task comments) used to call models only with the key saved in Settings, so a deployment that handed the server its key through the environment (the Factory's model key variable, else OPENROUTER_API_KEY) was told there was no model key and GET /v1/org/scope answered payer none; they now use the key saved in Settings when there is one, else the server's own key from its environment, and scope answers payer org. The server's key is still never answered by any route, not even its tail."
---

The Factory's model door already read the server's key from the environment (`cmd/codeaf/factory_meter_settings.go`), but the 28 places the server's own AI features ask for a model key read Settings alone. On a hosted deployment whose key lives only in the environment, every one of them refused with no model key, and a signed-in member read that the organization paid for nothing.

The server's key now reaches `serve.Config.ServerModelKey` under the same condition the meter uses (`servedBy == "factory" && !host.appHosted`), and `orgModelKey()` prefers the key saved in Settings so an operator can still choose a different key there. `GET /v1/org/keys` is unchanged: it lists Settings keys only and never carries the server's key or its tail.

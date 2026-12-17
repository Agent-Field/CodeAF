---
kind: fixed
title: Ask AI on an organization's jobs says plainly when this computer can't run it
pr: 3159
surface: [app, factory]
invalidates:
  - "Was true: Factory > Jobs > Ask AI on an organization's factory always showed an estimate and started a run on the organization's default model, then failed later with an unclear error (or priced a run that could not happen) when this computer offered no provider or none with that model. Is true: when the factory is a team organization and this computer's models.list does not offer the model, both the estimate and the start refuse with conflict: 'Ask AI runs on this computer and is paid with your own model key. This computer doesn't offer <model>, the model this organization uses. Connect a provider that offers it in Settings › Models.' A local or solo factory is never asked and behaves as before."
---

Ask AI in the jobs search bar always runs on the computer the window is on,
with that computer's own model key, whatever model the factory names. On an
organization's factory the model named is the organization's default model,
which the person's computer may not offer at all: no provider connected, or a
provider without that model. Until now the estimate priced the run and the
start registered one, and it failed later with an error that did not say why.

Now, when the factory is a team organization and this computer's models.list
does not offer the model, `factory.ai_search_estimate` and `factory.ai_search`
both refuse with `conflict` before any model is asked or run kept, in words
that name the model and point at Settings › Models. A local or solo factory is
never asked what this computer offers and behaves exactly as before.

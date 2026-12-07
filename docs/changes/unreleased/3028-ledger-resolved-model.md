---
kind: changed
title: Spend rows name the model the provider served and keep the alias that was asked for
pr: 3028
surface: [engine, factory]
invalidates:
  - A spend ledger row asked on a floating alias such as `~deepseek/deepseek-v4-flash-latest` used to name the alias; it now names the concrete model the provider served and keeps the alias in `model_requested`.
---

Ledger rows in `usage.jsonl` and node usage events name the resolved model id
from the provider's answer in `model`, and add `model_requested` only when the
asked id differs. A provider that names no model leaves `model` as the asked id.
Factory AI calls without a provider cost are still priced by the asked slug
first, so a floating alias keeps its catalog price.

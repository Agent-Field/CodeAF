---
kind: fixed
title: Task models settings accept a pinned free model
pr: 3057
surface: [app]
invalidates:
  - "The task models settings refused a `:free` model pinned to a role or as the one model, with `\"free\" is not a thinking level`. They now accept it when OpenRouter is the provider or none is named and the catalog lists both that free pool and its paid model, and the pin keeps the free pool instead of the paid model beside it."
---

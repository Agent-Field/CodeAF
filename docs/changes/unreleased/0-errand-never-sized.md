---
kind: changed
title: Errands are never sized; long answers are continued, broken JSON repaired, and only a stall ends a call
pr: 0
surface: [engine]
invalidates:
  - "agents.errand clamped max_tokens to 8192 (default 400) and deadline_ms to 1–60s, so a long or thinking answer was cut and a feature saw invalid_json or deadline. An errand now sends no output bound, continues a length-cut answer up to 3 times, repairs unparseable JSON once against the caller's schema, and waits while the call shows progress (a 45s stall is retried once, then deadline)."
  - "roles.build and skills drafts were priced and sent with 1,024 / 2,048 output tokens, so a thinking model's JSON was cut and the person saw a failed draft. Both are priced and sent with room for a whole answer (16,384); the approved estimate stays the spend guard."
---

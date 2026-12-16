---
kind: fixed
title: Headless results report cached input tokens, and spend checks stop counting them as free
pr: 3139
surface: [engine, docs]
invalidates:
  - "The headless --json result's tokens object had only in and out; it now also has cached, the part of in served from the provider's prompt cache, on exec, do, run and chat --once."
  - "codeaf exec's usage ledger and the run engine's delegate worker dropped cache reads; both keep them now."
  - "A spend check on a priced model with no published cache-read price counted cached tokens at zero; it now counts them at the input price when the provider sends no cost."
---

CodeAF already reused provider prompt caches; the numbers a benchmark reads simply left them out.

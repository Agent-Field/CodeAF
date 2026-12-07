---
kind: fixed
title: Afi actions priced before they run work again on a floating model alias
pr: 3046
surface: [engine, app, factory, chat]
invalidates:
  - "A quote-first call on a floating router alias such as ~deepseek/deepseek-v4-flash-latest was refused with 'no available price'; it is now priced at the alias target's endpoint rates and still sent to the alias."
---

The router lists no endpoints under an alias, so its rates are read from the
alias target the model catalog names. An alias the catalog cannot resolve is
still refused before anything is spent.

---
kind: added
pr: 3027
title: Afi's shadow mode names the setup it still needs, and Afi's brain can be pinned from the app
surface: [app, docs]
---
In shadow mode, afi.brain.status carries `setup`: a `model_pin` step while the afi role has no pin of its own (with the
model the role resolves to, named and priced from the catalog, or the priced models to choose from) and a `google` step
while no Google account is connected. settings.models.set takes `pins.afi` and refuses a model with no published price,
because every brain call is priced before it is sent.

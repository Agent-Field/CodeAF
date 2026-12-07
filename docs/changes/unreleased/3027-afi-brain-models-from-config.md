---
kind: changed
pr: 3027
title: Afi's brain prices triage at its model route's rates and its eval tools take models from flags
surface: [engine]
invalidates:
  - "Was true: Afi's triage reserved spend at one model's list price written into the build. Is true now: each call is priced at the afi route's model and published rates, read before the call, and a model with no known price is not called; the signal waits for a later step."
  - "Was true: afieval's judge defaulted to a built-in model and price. Is true now: -live needs -judge-model, -judge-in-per-m, -judge-out-per-m and -afi-model, and the report warns unless the judge is the -approved-judge model."
  - "Was true: a replay priced its recorded answers at a built-in list price. Is true now: it uses the rates it is given (afieval's -afi-model and prices), else reports the model as recorded and the spend as unpriced."
---
The prompt eval reads its one model from AFI_PE_MODEL, and the simulator's prose
writer takes its model from the caller (sim.Options.BodyModel).

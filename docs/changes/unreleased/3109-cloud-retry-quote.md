---
kind: fixed
title: Try again uses the hosted runner's model and the remaining job budget
pr: 3109
surface: [factory, docs]
invalidates:
  - "A hosted retry could carry a quote the organization could not enforce. A new Try again approval clears that unused quote and gives the runner fresh model access."
  - "A retry could offer a model the runner refused. Ready runners now refresh their Task models policy when checking for work. Estimates and approvals refuse mixed or changed routes."
  - "The first approval could miss charges from before an upgrade. It now counts earlier job spending and model bills, including bills the runner has yet to report."
  - "An old request or a shared service refusal could consume or block a new allowance. Each request stays with the grants that admitted it."
---

**Try again** reruns a failed step. On a hosted runner, the new job cap is
prior spending plus the approved allowance. Approval waits for outstanding
model calls to finish. Later steps keep the same route, and a replacement
runner must allow the approved retry model. A fresh approval can also
replace an unused **Start now** chat quote.

The server now enforces the 4,096 output tokens it reserves when a call
omits the limit. **Continue** restores model access at the raised job cap.
Upgrades exclude bills cleared by **Bring back** from the current job budget.

**Send back** for a proof is not available yet on hosted runners, including from
older desktops. Local OpenRouter runners keep their existing proof quotes
and job budgets. The app uses the current Task models setting for older
local runners that still report their original model.

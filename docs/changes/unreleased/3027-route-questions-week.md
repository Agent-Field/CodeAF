---
kind: added
title: factory.routes counts each rule's AI questions this week
pr: 3027
surface: [engine]
invalidates:
  - "Was true: a routing rule's AI answers were kept on each job without their cost, and nothing counted them per rule. Is true now: the judge's cost across its tries is kept on the answer (`usd`), and `factory.routes` carries `questions_week {rule: {asked, yes, usd}}` over the readable jobs (hello `factory.route_questions_week`). A job keeps one answer per rule, so a re-ask after the item's words changed counts once; answers kept before this change add no cost."
---

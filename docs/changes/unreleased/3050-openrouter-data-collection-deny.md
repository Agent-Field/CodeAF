---
kind: changed
title: Every OpenRouter request asks for providers that do not collect or train on data
pr: 3050
surface: [engine, chat, docs]
invalidates:
  - "Was true: a request to OpenRouter with simple routing, or the widened retry, carried no provider object, and whether a provider kept or trained on a prompt was the provider's policy and the account's privacy setting. Is true now: every request to an openrouter.ai base carries provider.data_collection set to deny, so only providers that do not collect or train on user data are asked, whatever the account setting says."
  - "Was true: a turn whose model had no eligible provider ended on the generic sentence that the request did not get through. Is true now: a data-policy refusal that spent the ladder ends on a sentence saying no provider serving the model promises not to keep or train on the data, and to pick another model with /model."
  - "Was true: the manual said changing the OpenRouter privacy setting could bring back a provider the data policy had excluded, and that free routes were available when enabled. Is true now: the request-level rule outranks that setting, and most free routes are refused because their providers log or train on prompts."
---

The rule is always on and applies to chat, tasks, memory, images, speech, transcription, video, music and document reading sent to OpenRouter. A direct service and any other base are untouched.

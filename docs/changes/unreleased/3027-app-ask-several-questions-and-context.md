---
kind: added
title: An ask carries several separate questions, and asks.context writes Catch me up for a chat ask
pr: 3027
surface: [engine, app]
invalidates:
  - "Was true: the model's `ask` held one question, so three settings arrived as one free-text question. Is true now: `ask` takes `questions: [{id, question, options?: [{id?, label, recommended?, detail?}], allow_other?, optional?}]` (at most 8); the app's ask carries them as `questions`, `asks.answer` takes `answers: {<question id>: <option id or words>}`, and the model reads one `<id>: <answer>` line per question plus `left to you:` for optional questions left blank. `you_decide` takes each recommended answer."
  - "Was true: Catch me up existed only for organization asks (`afi.asks.context`). Is true now: `asks.context {agent?, askId, text?}` (hello `asks-context`) summarizes a local chat or agent ask from the ask and its conversation, or a card the engine does not know from its text, with one priced `deepseek/deepseek-v4.1-flash` call recorded in spend and kept per ask id. Both summaries now carry `line`, one sentence for the card's lip."
  - "Was true: the `ask` schema described `reason`, `stakes`, `label`, `subject`, `blocking.tasks`, `pick.wouldChange` and a block's `body` in words that restated their names. Is true now: those descriptions are gone, paying for `questions` within the prefix budget, and system.md no longer repeats the ask's reason, stakes, pick and structured answers, which the tool's own description states."
---

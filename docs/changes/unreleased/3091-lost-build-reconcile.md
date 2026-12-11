---
kind: fixed
title: Lost builds end their steps and job state agrees with what needs attention
pr: 3091
surface: [factory, engine, app, docs]
invalidates:
  - "A missing AgentField execution could be polled forever while its build stayed running. Execution status, node instance changes and a 30-minute progress deadline now end lost builds, and startup checks saved executions."
  - "A worker's lost refusal report could return started work to Backlog without a log line. Completion now carries the reason, and the store supplies an explanation for otherwise silent returns."
  - "Organization jobs could offer Take over although their chats were unavailable to this engine. The capability now uses the same local-host rule as the action."
  - "A queued stall handed to its person could retain its queue position and stay outside Needs you. Its projected state and Needs-you grouping now agree with its wait."
---

Lost builds keep their work and spending, fail their owning step, release
execution capacity and model access, and allow the ordinary Try again path.
Approval waits are exempt from inactivity expiry; explicit loss still ends them.
A legacy live build left in Backlog is offered to a runner for reconciliation.

Lease expiry and hand-back also explain why a job waits again. A return is
already explained when the log's last line is the worker's refusal or says the
job's recorded failure; one rule (factory.LineExplainsReturn) decides that for
the store's fallback line and for the worker's own completion (#3069).

Bring back still clears the dropped job's run and log; it adds no fallback
line. Lease expiry before the first report keeps its question and failure
without creating a run stream. Completion reasons pass through the same lease
ownership check as reports, so an expired worker cannot alter a replacement run.

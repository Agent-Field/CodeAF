---
kind: added
title: Organization Factory model calls are metered, attributed and capped through the server's door
pr: 3030
surface: [factory, docs]
invalidates:
  - "In an organization, the runner, SWE-AF and PR-AF used to call the model provider directly with their own copy of OPENROUTER_API_KEY, so their spend was in no ledger and no limit stopped it. They now hold a Factory model access instead of the key and reach their model through the organization server's /v1/factory/model door, which meters every call into the Factory ledger."
  - "A Factory job's own view used to count only the factory's own small calls, so a SWE-AF run billed at about $0.56 read $0.00027. A job's lifetime spend now includes what its reasoner nodes spent, at the provider-billed cost."
  - "docs/organizations.md used to say Factory spend was not in the spend table and no limit stopped it. Factory spend is now kept in a Factory ledger that stays apart from chat spend, and a job's budget and the policy's monthly caps (organization, repo, team) refuse a call before it is made."
---
Each Factory call records its job, step, repo, role, model, the @handle of the person who started the job, and the team. It
is recorded at the cost the provider billed, beside the door's quote, and a call that cost more than its quote is flagged.

A job that reaches its own budget pauses and asks the person who started it to raise the budget or stop.

`/v1/factory/spend`, `/v1/factory/spend/jobs/{job}` and `/v1/factory/spend/top` return spend by job, repo, person and
team, for this month or the last 30 days. Members see the jobs they started; the operator sees all of them.
docs/design/factory-metering-wire.md has the fields.

`./setup.sh` adds the three Factory model accesses to an existing `.env`.

Limits: a node call made while two jobs run on the same node is recorded under no job, though it is still held to the
smallest budget either job has left. The server does not save job grants across a restart.

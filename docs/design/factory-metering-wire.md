# Factory metering: wire note for the desk

The organization server meters every model call a Factory job makes through its
**Factory model door**. Each call lands in the **Factory ledger**, which is kept
apart from chat spend. Factory money never shows up in anyone's My space, in a
chat's total or under a chat limit. Chat money never counts against a job's
budget.

This note covers the read side the desk binds to, and the runner's grant routes
for reference. The Go types are in `internal/factory/api/factory_meter.go`.

## Words

- **Factory ledger**: one row for each metered Factory model call. A row holds
  the job, step, repo, role (worker, planner or checker), model, service
  (runner, swe-af, pr-af), the @handle of the person who started the job, the
  team, the tokens, the **quote**, and the **billed cost**.
- **Quote**: the door's estimate before the call, from the catalog's published
  price: the whole input at the input price plus the output allowance at the
  output price.
- **Billed cost**: what the provider billed for the call. It comes from the
  `usage.cost` in the reply, or from OpenRouter's generation receipt when a
  stream was cut. It is never an estimate.
- **Over quote**: a call whose billed cost was higher than its quote.
- **Window**: `month` is the current calendar month in UTC. `30d` is the last 30
  days.

## Who sees what

Admins see everything; `scope` reads `all`. The admins are the organization's
operator and every member named an administrator. Everyone else sees only the jobs they started; `scope` reads `mine`.
Someone else's job comes back as 404 "That job has no Factory spend.", the same
answer as a job with no spend.

The operator's answers name every repository. A member named an administrator
reads every total, person, team and job, but a repository is named to them only
when they could open it or a job of their own ran in it. By repository
(`by=repo`, and `repos` in the top spenders) the spend of every other
repository is one row whose `key` is empty, inside the same `usd`; draw it as
"Other repositories". On such a job's page `repo` is absent.

All read routes need the normal sign-in (bearer or session).

## GET /v1/factory/spend

Query:

- `by`: `job`, `repo`, `person` or `team`. The default is `job`.
- `window`: `month` or `30d`. The default is `month`.

Rows come biggest spender first. `key` is the job number as text, the repo
(`owner/name`), the person's handle or the team's name. An empty key means a
call with nothing to attribute it to. For example, a call SWE-AF made with its
service access while two jobs were live on SWE-AF goes to no job. A node that
carries its job's own access (below) is never in that case.

```json
{
  "by": "repo",
  "window": "month",
  "since": "2026-12-01T00:00:00Z",
  "scope": "all",
  "usd": 3.5,
  "rows": [
    {"key": "acme/web", "usd": 2.5, "quote_usd": 1.1, "calls": 14, "over_quote": 2},
    {"key": "acme/api", "usd": 1.0, "quote_usd": 2.0, "calls": 9, "over_quote": 0}
  ]
}
```

## GET /v1/factory/spend/jobs/{job}

One job's quotes set against what the provider billed, call by call, oldest
first.

```json
{
  "job": 40,
  "repo": "acme/api",
  "started_by": "abir",
  "team": "Platform",
  "usd": 0.56,
  "quote_usd": 0.0003,
  "over_quote": 1,
  "calls": [
    {
      "at": "2026-12-03T10:12:01.52Z",
      "step": "build",
      "role": "worker",
      "model": "deepseek/deepseek-v4.1-flash",
      "service": "swe-af",
      "tokens_in": 41200,
      "tokens_out": 3100,
      "cached": 30000,
      "quote_usd": 0.0003,
      "usd": 0.56,
      "over_quote": true,
      "generation_id": "gen-1764756721-abc"
    }
  ]
}
```

## GET /v1/factory/spend/top

Query: `window` (`month` or `30d`). Returns the top five of each group,
biggest first.

```json
{
  "window": "30d",
  "since": "2026-11-03T10:00:00Z",
  "scope": "all",
  "jobs":   [{"key": "2", "usd": 0.02, "quote_usd": 0.02, "calls": 2, "over_quote": 0}],
  "repos":  [{"key": "acme/web", "usd": 0.02, "quote_usd": 0.02, "calls": 2, "over_quote": 0}],
  "people": [{"key": "mia", "usd": 0.02, "quote_usd": 0.02, "calls": 2, "over_quote": 0}],
  "teams":  [{"key": "Growth", "usd": 0.02, "quote_usd": 0.02, "calls": 2, "over_quote": 0}]
}
```

## Limits (organization policy)

The caps live in the organization policy (`GET/PUT /v1/org/policy`) under
`factory`. All of them are optional, and zero means no limit.

```json
{
  "factory": {
    "job_budget_usd": 2,
    "monthly_cap_usd": 200,
    "repo_monthly_cap_usd": {"acme/api": 50},
    "team_monthly_cap_usd": {"Platform": 120}
  }
}
```

`job_budget_usd` applies to a job that has no budget of its own. A job's own
budget is the one the person set on the job.

Before each call, the door quotes it against the smallest room left among four
limits: the job's budget, its repo's cap, its team's cap and the
organization's cap. Calls still out hold their quotes on every limit they
count toward, so two jobs in one repo running at once never pass its cap
between them. It refuses the call with HTTP 402 when the limit is already
reached or when the quote would pass what is left. The refusal names the limit:

- job: "Factory job #21 has reached its budget of $0.10, so it is paused. @abir
  can raise the budget or stop the job."
- repo: "The repository acme/api has reached its monthly Factory cap of $50.00,
  so its jobs are paused. An admin can raise the cap in the organization's
  policy."

The team and organization refusals follow the same pattern.

When the job's own budget is the limit, the runner copies the node spend into
the job. The job's existing budget stop then asks the person who started it to
raise the budget or stop the job (`needs you`). When a repo, team or
organization cap is the limit, the job pauses too: it asks the person who
started it (`needs you`, a spending limit, question kind `spend_cap`) with the
cap's sentence and "Carry on once the cap is raised, or stop?". Yes runs the
step again only when the caps now leave room for the quote the door refused;
while a cap is still in the way the job stays paused and asks again with that
cap's sentence; no stops the job. Auto
never answers it. The job's `needs_you` carries it as its `question`, kind
`spend_cap`, options `yes` and `no`, with its own `id`; only the job's person
may answer it.

## Runner routes (not for the desk)

These routes take the runner's Factory service access as the bearer and do not
use a sign-in.

- `POST /v1/factory/model-access` registers a step's grant. Body:
  `{"job","step","role","repo","started_by","team","services":["swe-af"],"budget_usd"}`.
  The answer is `{"job","model_url","token":"cfj_…","expires_at","budget_usd"}`.
  Registering again replaces the grant (a new step, a raised budget) and
  reopens a capped one.
- `GET /v1/factory/model-access/{job}` returns
  `{"job","state":"open"|"capped","words","limit","spent_usd","node_spent_usd","budget_usd"}`.
- `DELETE /v1/factory/model-access/{job}` ends the grant.
- `POST /v1/factory/model-access/check` asks, before a yes at a cap runs the
  step again, whether the repo, team and organization caps leave room for a
  quote: body `{"grant": {…}, "quote_usd"}`, answer
  `{"job","state":"open"|"capped","words","limit","quote_usd"}`. The job's own
  budget is not part of it. The grant state's `quote_usd` is the quote of the
  call the door refused when it capped the grant.

The server keeps each grant in the Factory store with its expiry, whether a
limit capped it, and the hashes of the job accesses minted for it (never the
accesses). A step that is running when the server restarts keeps its job's
access. Ending the grant deletes it.

The runner hands each step's node its job's own access with the step: a
reasoner that declares a string input field `model_access` gets the `cfj_…` in
it. A node that calls the door with that access books every call to that job,
as the node's service, even while other jobs run on the same node. A reasoner
that does not declare the field is sent no access and calls with its service
access, attributed as above.

The model address is `/v1/factory/model`. An OpenAI-style client adds
`/chat/completions`. It accepts a job's own access (`cfj_…`) or a service
access. It never accepts a provider key.

The runner's own model calls (a job's conversations, judging, triage, the
failure summary) use the runner's service access and name their job in the
header `X-Codeaf-Factory-Job: <job>`. The door books such a call to that job
as the runner's, and holds it to the job's budget and caps. Before the first
one for a job the door holds no access for (before the job's first step,
between steps, after its last), the runner registers a grant for its own calls
alone (`"services": ["runner"]`). A runner call naming a job with no live
grant is refused (403), never booked to no job. A runner call that names no
job is booked to no job, even while a job's step is live.

A grant capped at a limit is not ended when the step settles. While it is
capped, the door refuses every call for that job (402, the limit's sentence),
the node's and the runner's own, until the runner registers the job again
(a yes at the cap, a raised budget).

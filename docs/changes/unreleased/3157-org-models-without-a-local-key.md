---
kind: fixed
title: An organization admin can list and choose the organization's model without a local provider key
pr: 3157
surface: [factory, app]
invalidates:
  - "Was true: factory.spending_set checked default_model and repo_models against the local app's models.list on every connection, so an organization operator whose Mac had no local provider key could not pick or change the organization's model. Is true: a team organization server now exposes GET /v1/org/models (feature org_models, operator-only, cached for 10 minutes), checks default_model and repo_models on PATCH /v1/spending against that catalog when available (normalizing case and falling open on catalog outage), appwire exposes factory.org_models with hello feature org_models, and factory.spending_set skips the local models.list check for team organization connections while keeping it for local and solo factories."
---

An organization operator whose local app has no provider key connected can now list and pick the organization's model from the organization server itself rather than relying on the local machine's `models.list`:

- Team organization servers with a store mount `GET /v1/org/models` (operator-only; members get 403 and guests get the guest refusal; solo and in-app servers leave it unmounted for 404) and advertise `org_models` in `/v1/features`. Results come from the organization provider's text-model catalog using the org key when configured (or the public catalog otherwise), cached for 10 minutes with single-flight fetching and no caching of failures (503 when unavailable).
- `PATCH /v1/spending` checks non-empty `default_model` and `repo_models` picks against the organization catalog when available, refusing unknown ids with 400 and storing the catalog's own spelling; if the catalog cannot be read, the write proceeds as before.
- `internal/appwire` adds `factory.org_models` (`OrgConn -> OrgModels`, `GET /v1/org/models`) and the `org_models` hello feature word.
- `FactorySpendingSet` skips the local `offeredModel` / `repo_models` check when targeting a team organization server so the org server validates picks itself; local and solo factories keep the local check unchanged.

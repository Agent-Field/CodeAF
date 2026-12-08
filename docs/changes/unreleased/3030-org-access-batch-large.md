---
kind: fixed
title: An access batch can take away more than a hundred grants at once
pr: 3030
surface: [engine, app, factory]
invalidates:
  - "Was true: an access batch's `remove`, and each expectation's `grants`, were capped at 100 entries, so taking off a subject who held 101 live grants on one item failed while separate removals of the same rows would have worked. Is true now: a server and engine that say `org_access_batch_large` take those lists as long as the item's rows: each id must be a distinct live stored grant on the item (named twice is 422, missing or lapsed is 412), and the engine relays up to 5000 in each. `add`, `shares` and the number of `expect` entries stay at 100."
---

A valid list can never be longer than the rows the item holds, so the
transaction still checks every row it names. The largest batch the engine
relays is about 400 KB, well inside the 1 MiB the route reads.

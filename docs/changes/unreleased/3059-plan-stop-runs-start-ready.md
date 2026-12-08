---
kind: added
title: stop a plan in one step, keep each task run's record, and start what's ready across projects
pr: 3059
surface: [factory, app]
invalidates:
  - "Was true: stopping a plan meant stopping each running task by hand, and the rest of the plan went on starting by itself as what it waited on finished. Is true now: POST /v1/workstreams/{id}/tasks/stop_plan stops the plan's running work and holds the rest Up next until a person presses the plan's Start (start_all on its group), which restarts the stopped work."
  - "Was true: a task kept only its latest run, as a lease, with no history of past runs. Is true now: every agent run is kept with start, end, outcome, steps, spend, doer and last activity, readable per task (GET …/tasks/{tid}/runs) and per plan (GET …/tasks/runs?group=)."
  - "Was true: starting ready work took one Start per task or per plan. Is true now: POST /v1/tasks/start_ready with scope mine starts every ready task of the caller and their own agents across projects, under the same limits, budgets and approvals, and lists what it left out and why; dry_run returns the same lists without starting anything."
---

The app protocol adds `factory.org_workstream_plan_stop`, `factory.org_workstream_task_runs`, `factory.org_workstream_plan_runs` and `factory.org_tasks_start_ready` under the hello feature `org_task_plan_runs`. Personal workstreams are not covered yet.

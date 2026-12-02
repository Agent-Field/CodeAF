# Afi actions coverage matrix

Baseline engine `4e09eb73a5` and desk `4365e5f4b8`. W means reversible write. A means approval required for destructive actions, spending, permission changes, or model changes. Existing scoped tools count as partial until the same user-facing write is verified. NONE means BUILD. RPC labels described as families still need field-level verification. This is the baseline for the requested domains. Additional desktop surfaces such as Canvas, devices and integrations still need enumeration before app-wide parity can be claimed.

## Projects

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create child | workstreamCreate / orgWorkstreamCreate | workstream.create / factory.org_workstream_create | ws_project_create (child only) | W |
| Create root or import | workstreamCreate / orgWorkstreamImport | workstream.create / factory.org_workstream_import | NONE | W |
| Rename, edit overview or review date | workstreamUpdate / orgWorkstreamUpdate | workstream.update / factory.org_workstream_update | NONE | W |
| Archive | workstreamUpdate / orgWorkstreamUpdate (archived) | workstream.update / factory.org_workstream_update | NONE | A |
| Restore | workstreamUpdate / orgWorkstreamUpdate (archived=false) | workstream.update / factory.org_workstream_update | NONE | W |
| Delete | orgWorkstreamDelete | factory.org_workstream_delete | NONE | A |
| Share with members or change owner | orgWorkstreamShares / orgWorkstreamOwner | factory.org_workstream_shares / factory.org_workstream_owner | NONE | A |

## Tasks

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create | workstreamTaskCreate | workstream.tasks.create | ws_task_create (scoped planning) | W |
| Edit title, body, brief, checklist or dependencies | workstreamTaskUpdate | workstream.tasks.update | ws_task_update (own-work subset) | W |
| Assign owner, person or agent | workstreamTaskUpdate | workstream.tasks.update | ws_task_create (initial assignment only) | W |
| Move state or project | workstreamTaskUpdate / workstreamTaskMoveToSpace | workstream.tasks.update / workstream.tasks.move_to_space | ws_task_update (own-work state subset) | W |
| Change due date or priority | workstreamTaskUpdate | workstream.tasks.update (due verified, priority needs verification) | ws_task_update (own-work due date only) | W |
| Comment | workstreamTaskComment | workstream.tasks.comment | ws_task_comment (scoped) | W |
| Answer Ask | workstreamTaskAnswer | workstream.tasks.answer | ws_ask_answer (approved quote) | W |
| Archive or delete | workstreamTaskUpdate / workstreamTaskDelete | workstream.tasks.update / workstream.tasks.delete | NONE | A |
| Restore | workstreamTaskRestore | workstream.tasks.restore | NONE | W |
| Start or retry paid work | workstreamTasksStartAll / org task work | workstream.tasks.start_all / factory.org_workstream_task_work | NONE | A |

## Standing orders

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create draft | ordersCreate | orders.create | ws_order_create (paused draft) | W |
| Edit | ordersAct(change) | orders.change | NONE | W/A (when it changes spend or permissions) |
| Pause | ordersAct(pause) | orders.pause | NONE | W |
| Resume or turn on | ordersAct(resume/ratify) | orders.resume / orders.ratify | NONE | A |
| Stop/remove | ordersAct(stop) | orders.stop | NONE | A |
| Run now | ordersRun | orders.run | NONE | A |

## Agents and chats

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create chat | agentsCreate / chatsCreate | agents.create / chats.create | ws_chat_start (planning chat only) | W |
| Send or queue a message | agentsSend / chatsSend / agentsQueue | agents.send / chats.send / agents.queue | ws_chat_start (initial planning brief only) | A when it triggers paid work |
| Rename | agentsRename | agents.rename | NONE | W |
| Steer or stop | agentsSteer / agentsStop | agents.steer / agents.stop | NONE | W/A when it triggers paid work |
| Archive/delete | agentsArchive / agentsDelete | agents.archive / agents.delete | NONE | A |

## Library

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create draft page | knowledgePageCreate | knowledge.pages.create | NONE | W |
| Edit or rename page | knowledgeEdit / knowledgeRename | knowledge.edit / knowledge.rename | NONE | W |
| Publish page | knowledgePagePublish | knowledge.pages.publish | NONE | A |
| Accept/reject learned | knowledgeReview | knowledge.review | NONE | W/A (depending on whether it deletes data) |
| Create collection | knowledgeCollectionCreate | knowledge.collections.create | NONE | W |
| Ask Library | knowledgeRecall / knowledgeRecallApproved | knowledge.recall | NONE (separate recall context exists) | A for priced recall |
| Delete or settle page | knowledgeDelete / knowledgeSettle | knowledge.delete / knowledge.settle | NONE | A |

## Factory

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create or start an issue job | factoryJobFromTask / factoryJobAct | factory.job_create / job-action RPCs | NONE (factory_floor is floor access, not job write parity) | A |
| Pause | factoryJobAct(pause) | factory.job_pause | NONE | W |
| Cancel/retry | factoryJobAct(cancel/retry) | factory.job_cancel / factory.job_retry | NONE | A |
| Approve gate or publish | factoryJobAct / factoryJobPublishAnyway | job-action RPCs / factory.job_publish_anyway | NONE | A |
| Edit pipeline or triggers | factoryPipelineCopySet / factoryRoutesSet / factoryAgentFieldAddTrigger | factory pipeline edit RPCs / factory.routes_set / factory.agentfield_add_trigger | NONE | A when changing execution/spend grants |
| Edit rules or runners | factoryRulesSet / orgAgentRunnerSet | factory.rules_set / org runner RPC | NONE | A |

## Org

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Invite or change roles | orgInviteCopy / org administration | factory.org_invite_create / org member-role RPC | org_propose_setup (setup proposal only) | A |
| Create or update team settings | orgTeamCreate / orgTeamRename / orgTeamAboutSet / orgTeamIntakeSet | factory.team_* | org_propose_setup (setup proposal only) | W/A if routing or spend changes |
| Add/remove member, set lead or delete team | orgTeamMemberAdd / orgTeamMemberRemove / orgTeamSetLead / orgTeamDelete | factory.team_* | org_propose_setup (setup proposal only) | A |

## Settings

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Models by role | settingsModelsSet / agentsSetModels | settings.models.set / agent model RPCs | NONE | A |
| Spending caps | factorySpendingSet / agentsBudgetSet | factory.spending_set / agent budget RPC | NONE | A for raises, W for reductions |
| Appearance | appearanceSet | appearance_set (Tauri; persistence path pending verification) | NONE | W |
| Autonomy, notifications and AI defaults | autonomySet / notifyPrefsSet / repoAiSet | settings and Tauri preference paths | NONE | A when it changes spending/permission, otherwise W |

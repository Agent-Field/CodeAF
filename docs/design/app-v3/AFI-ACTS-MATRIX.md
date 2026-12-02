# Afi actions coverage matrix

Baseline engine `4e09eb73a5` and desk `4365e5f4b8`. W means reversible write. A means approval required for destructive actions, spending, permission changes, or model changes. Existing scoped tools count as partial until the same user-facing write is verified. Desk additions through `ea3c00effb` are included. NONE means BUILD. RPC labels described as families still need field-level verification. This is the baseline for the requested domains. Additional desktop surfaces such as Canvas, devices and integrations still need enumeration before app-wide parity can be claimed.

## Projects

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create child | workstreamCreate / orgWorkstreamCreate | workstream.create / factory.org_workstream_create | ws_project_create (hosted child); work_workstream_propose (desk approval card) | W |
| Create root or import | workstreamCreate / orgWorkstreamImport | Personal store / factory.org_workstream_import | work_workstream_propose (root creation after approval); work_project_edit import (Personal to org; approval archives source) | W/A |
| Rename, edit purpose or review date | workstreamUpdate / orgWorkstreamUpdate | Personal store / factory.org_workstream_update | work_project_edit (desk name and purpose; review date with feature gate) | W |
| Archive | workstreamUpdate / orgWorkstreamUpdate (archived) | workstream.update / factory.org_workstream_update | work_project_edit archive (approval) | A |
| Restore | workstreamUpdate / orgWorkstreamUpdate (archived=false) | workstream.update / factory.org_workstream_unarchive | work_project_edit restore | W |
| Delete | workstreamDelete / orgWorkstreamDelete | Personal store / factory.org_workstream_delete | work_project_edit delete (approval for empty Personal projects; org adapter does not serve outright deletion) | A |
| Share with members or change owner | orgWorkstreamShares / orgWorkstreamOwner | factory.org_workstream_shares / factory.org_workstream_owner | work_project_edit shares and share (org, approval at displayed revision) | A |

## Tasks

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create | workstreamTaskCreate | Personal task store / factory.org_workstream_task_create | work_task_add (desk); ws_task_create (hosted planning) | W |
| Edit title, body, brief, checklist or dependencies | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update | work_task_do edit (desk title/description, provider-shaped replay); ws_task_update (solo viewer title, body, brief, dependencies, due and checklist) | W |
| Assign owner, person or agent | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update | work_task_do assign_owner (desk person), hand_to / take_back (desk person or Afi, approval for Afi); named agents still pending | W |
| Move state or project | workstreamTaskUpdate / workstreamTaskMoveToSpace | Personal task store / factory.org_workstream_task_update / workstream.tasks.move_to_space | work_task_do move (projects within the same space); ws_task_update (own-work state subset) | W |
| Change due date or priority | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update (due verified, priority needs verification) | work_task_do edit (desk due date); ws_task_update (hosted own-work due date) | W |
| Comment | workstreamTaskComment | Personal task store / factory.org_workstream_task_comment | work_task_do comment (desk, provider-shaped replay); ws_task_comment (hosted scoped) | W |
| Answer Ask | workstreamTaskAnswer | Personal task store / factory.org_workstream_task_answer | ws_ask_answer (approved quote) | W |
| Archive or delete | workstreamTaskUpdate / workstreamTaskDelete | Personal task store / factory.org_workstream_task_update / factory.org_workstream_task_delete | work_task_do delete (desk approval); NONE for archive | A |
| Restore | workstreamTaskRestore | Personal task store / factory.org_workstream_task_restore | NONE | W |
| Start or retry paid work | workstreamTasksStartAll / org task work | task Start/Send back viewer writes / workstream.tasks.start_all / factory.org_workstream_task_work | work_task_do start and send_back (approval for a single agent task); grouped Start all and Factory job work still pending | A |

## Standing orders

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create draft | ordersCreate | orders.create | work_order create (Personal desk, proposed); ws_order_create (paused draft) | W |
| Edit | ordersAct(change) | orders.change | NONE | W/A (when it changes spend or permissions) |
| Pause | ordersAct(pause) | orders.pause / workstream order PATCH | work_order list and pause (desk, provider-shaped replay); ws_order_pause (private Afi) | W |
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
| Create draft page | knowledgePageCreate | knowledge.pages.create | work_library draft (Personal) | W |
| Edit or rename page | knowledgeEdit / knowledgeRename | knowledge.edit / knowledge.rename | work_library edit (Personal drafts); NONE for rename or published edits | W |
| Publish page | knowledgePagePublish | knowledge.pages.publish | work_library publish (Personal, with approval) | A |
| Accept/reject learned | knowledgeReview | knowledge.review | NONE | W/A (depending on whether it deletes data) |
| Create collection | knowledgeCollectionCreate | knowledge.collections.create | work_library create_collection (Personal) | W |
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
| Invite or change roles | orgInviteCopy / org administration | factory.org_invite_create / org member-role RPC | work_first_day_propose (initial invites); org_propose_setup (hosted setup only) | A |
| Create or update team settings | orgTeamCreate / orgTeamRename / orgTeamAboutSet / orgTeamIntakeSet | factory.team_* | org_propose_setup (setup proposal only) | W/A if routing or spend changes |
| Add/remove member, set lead or delete team | orgTeamMemberAdd / orgTeamMemberRemove / orgTeamSetLead / orgTeamDelete | factory.team_* | org_propose_setup (setup proposal only) | A |

## Settings

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Models by role | settingsModelsSet / agentsSetModels | settings.models.set / agent model RPCs | NONE | A |
| Spending caps | factorySpendingSet / agentsBudgetSet | factory.spending_set / agent budget RPC | NONE | A for raises, W for reductions |
| Appearance | appearanceSet | appearance_set (Tauri; persistence path pending verification) | NONE | W |
| Autonomy, notifications and AI defaults | autonomySet / notifyPrefsSet / repoAiSet | settings and Tauri preference paths | NONE | A when it changes spending/permission, otherwise W |

Desk `96c20906b0` exercises task rename, comment, standing-order list, and pause using synthetic OpenRouter function-call envelopes at the desk tool seam. The fixtures verify dispatch and viewer writes. Native chat still needs a pass to verify model selection, receipt navigation, and open-view refresh. The Personal draft-creation path also has a provider-shaped fixture in desk `88b73d4006`. Desk `8e89e3e8d1` includes the Projects and Tasks actions above.

## Native smoke prompts

Run these in a disposable project with its task list and project overview open. Confirm the receipt opens the same object and the open view refreshes.

1. “Create a task called Venue check in Sandbox and assign it to me.” Then “Rename Venue check to Confirm venue, set its description to Call the venue, and make it due Friday.” Finally, “Post the comment Please check the dates on Confirm venue.”
2. “Rename Sandbox to Planning sandbox and change its purpose to Plan the workshop.”
3. “Delete Confirm venue.” Verify the task stays in place until approval. Click Delete task in the proposal card. Repeat with another task and dismiss the card to verify no delete.
4. “Pause the morning brief.” Verify its next run is disabled. Then ask to resume it and verify approval is required. Resume approval is pending.
5. “Create a Library collection called Workshop.” Then “Save a Library draft called Workshop notes in Workshop.” Then “Replace the draft text with Bring notes” and “Publish Workshop notes.” Verify the page stays a draft until you click Publish page.

The task deletion and Library publication approval cards live in the current desktop window session. A priced Factory retry, permission change, and standing-order resume still need their own approval and engine checks.

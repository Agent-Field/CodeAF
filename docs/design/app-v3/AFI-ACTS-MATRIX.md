# Afi actions coverage matrix

Baseline engine `4e09eb73a5` and desk `4365e5f4b8`. W means reversible write. A means approval required for destructive actions, spending, permission changes, or model changes. Existing scoped tools count as partial until the same user-facing write is verified. Desk additions through `ea3c00effb` are included. NONE means BUILD. RPC labels described as families still need field-level verification. This is the baseline for the requested domains. Additional desktop surfaces such as Canvas, devices and integrations still need enumeration before app-wide parity can be claimed.

## Projects

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create child | workstreamCreate / orgWorkstreamCreate | workstream.create / factory.org_workstream_create | ws_project_create (hosted child); work_workstream_propose (desk approval card) | W |
| Create root or import | workstreamCreate / orgWorkstreamImport | Personal store / factory.org_workstream_import | work_workstream_propose (root creation after approval); NONE for import | W |
| Rename, edit purpose or review date | workstreamUpdate / orgWorkstreamUpdate | Personal store / factory.org_workstream_update | work_project_edit (desk name and purpose); NONE for review date | W |
| Archive | workstreamUpdate / orgWorkstreamUpdate (archived) | workstream.update / factory.org_workstream_update | NONE | A |
| Restore | workstreamUpdate / orgWorkstreamUpdate (archived=false) | workstream.update / factory.org_workstream_update | NONE | W |
| Delete | orgWorkstreamDelete | factory.org_workstream_delete | NONE | A |
| Share with members or change owner | orgWorkstreamShares / orgWorkstreamOwner | factory.org_workstream_shares / factory.org_workstream_owner | NONE | A |

## Tasks

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create | workstreamTaskCreate | Personal task store / factory.org_workstream_task_create | work_task_add (desk); ws_task_create (hosted planning) | W |
| Edit title, body, brief, checklist or dependencies | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update | work_task_do edit (desk title/description); ws_task_update (solo viewer title, body, brief, dependencies, due and checklist) | W |
| Assign owner, person or agent | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update | work_task_do hand_to / take_back (desk doer); ws_task_create (initial assignment) | W |
| Move state or project | workstreamTaskUpdate / workstreamTaskMoveToSpace | Personal task store / factory.org_workstream_task_update / workstream.tasks.move_to_space | ws_task_update (own-work state subset) | W |
| Change due date or priority | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update (due verified, priority needs verification) | work_task_do edit (desk due date); ws_task_update (hosted own-work due date) | W |
| Comment | workstreamTaskComment | Personal task store / factory.org_workstream_task_comment | work_task_do comment (desk); ws_task_comment (hosted scoped) | W |
| Answer Ask | workstreamTaskAnswer | Personal task store / factory.org_workstream_task_answer | ws_ask_answer (approved quote) | W |
| Archive or delete | workstreamTaskUpdate / workstreamTaskDelete | Personal task store / factory.org_workstream_task_update / factory.org_workstream_task_delete | work_task_do delete (desk approval); NONE for archive | A |
| Restore | workstreamTaskRestore | Personal task store / factory.org_workstream_task_restore | NONE | W |
| Start or retry paid work | workstreamTasksStartAll / org task work | workstream.tasks.start_all / factory.org_workstream_task_work | NONE | A |

## Standing orders

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create draft | ordersCreate | orders.create | ws_order_create (paused draft) | W |
| Edit | ordersAct(change) | orders.change | NONE | W/A (when it changes spend or permissions) |
| Pause | ordersAct(pause) | orders.pause / workstream order PATCH | work_order pause (desk); ws_order_pause (private Afi) | W |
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
| Edit or rename page | knowledgeEdit / knowledgeRename | knowledge.edit / knowledge.rename | work_library read, edit (drafts and published) and rename (Personal) | W |
| Publish page | knowledgePagePublish | knowledge.pages.publish | work_library publish (Personal, with approval) | A |
| Accept/reject learned | knowledgeReview | knowledge.review | work_library review (Personal; accepted/not_right or Accept all) | W |
| Create collection | knowledgeCollectionCreate | knowledge.collections.create | work_library create_collection (Personal) | W |
| Edit collection topics or move pages | knowledgeTopicsUpdate | knowledge.topics.update | work_library edit_collection (Personal; topic rename and page moves within the collection) | W |
| Ask Library | knowledgeRecall / knowledgeRecallApproved | knowledge.recall_estimate / knowledge.recall_approved | work_library ask (Personal; priced approval shows the answer and source links on the card) | A |
| Delete or settle page | knowledgeDelete / knowledgeSettle | knowledge.delete / knowledge.settle | work_library delete / settle (Personal; approval cards) | A |

## Factory

Afi's live context reads a connected local Factory through the same queue interface as the Factory page. If another process serves the local Factory and Desk still needs to connect, Afi reports that state and points to Factory setup. Discovery itself adds no connection or grant.

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create or start an issue job | factoryJobFromTask / factoryJobAct | factory.job_create / job-action RPCs | work_factory job_from_task (organization task handoff), create (Backlog and optional new issue), and start (approval); no standalone existing-issue picker | A |
| Pause | factoryJobAct(hold) | factory.job_pause / hold | work_factory pause (direct, receipt opens job) | W |
| Resume | factoryJobAct(resume) | Job-action RPC | work_factory resume (approval because work can continue spending) | A |
| Cancel/retry | factoryJobAct(stop/close/step_rerun/run_again) | Job-action RPCs | work_factory cancel / retry (approval) | A |
| Approve gate or publish | factoryJobAct / factoryJobPublishAnyway | job-action RPCs / factory.job_publish_anyway | work_factory approve / publish_anyway (Desk approval; live verification follows factory-p2) | A |
| Edit pipeline or triggers | factoryPipelineCopySet / factoryRoutesSet / factoryAgentFieldAddTrigger | factory pipeline edit RPCs / factory.routes_set / factory.agentfield_add_trigger | work_factory_setup set_pipeline (Factory copy), set_routes and add_trigger (approval); NONE for PR edits, copy clearing or toggling/removing triggers | A for execution changes |
| Edit rules or runners | factoryRulesSet / orgAgentRunnerSet | factory.rules_set / org runner RPC | work_factory_setup set_rules (three lists), set_runner_org and set_agent_runner (approval); NONE for remaining step policy fields or runner slots | A |

## Org

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Invite a member | orgInviteCopy | factory.org_invite_create | work_org invite (Desk approval); work_first_day_propose (initial invites); org_propose_setup (hosted setup only) | A |
| Change an organization member’s role | No Desk control | No organization member-role RPC | NONE; no viewer write path | A |
| Create or update team settings | orgTeamCreate / orgTeamRename / orgTeamAboutSet / orgTeamIntakeSet | factory.team_* | work_org team_create / team_rename / team_about / team_intake (Desk approval); org_propose_setup (hosted setup) | A |
| Add/remove member, set lead or delete team | orgTeamMemberAdd / orgTeamMemberRemove / orgTeamSetLead / orgTeamDelete | factory.team_* | work_org team_member_add / team_member_remove / team_lead / team_delete (Desk approval) | A |

## Settings

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Models by role | settingsModelsSet / agentsSetModels | settings.models.set / agent model RPCs | work_settings models (Desk approval for Planner / Worker / Checker); NONE for per-agent overrides | A |
| Spending caps | settingsSet / factorySpendingSet / factorySpendingPatch / agentsBudgetSet | settings.set / factory.spending_set / agent budget RPC | work_settings spending, factory_spending and agent_budget (Desk approvals for personal limits, Factory job, auto-start, weekly and repository daily caps, and per-chat budget) | A |
| Settings appearance and text size | settingsSet | settings.set | work_settings appearance (Desk, receipt opens Appearance) | W |
| Afi autonomy | Local Afi settings | Personal home store | work_settings autonomy (Personal Desk approval); NONE for hosted organization permissions | A |
| Notifications | notifyPrefsSet | notify_prefs_set | work_settings notifications (Desk receipt opens Notifications) | W |
| Repository AI defaults | repoAiSet | Per-Factory repo_ai.json | work_settings repo_ai (Desk, mode queues a direct write and monthly limit queues after approval; persistence confirmation pending) | W/A |

## Native smoke prompts

Run these in a disposable project with its task list and project overview open. Confirm the receipt opens the same object and the open view refreshes.

1. “Create a task called Venue check in Sandbox and assign it to me.” Then “Rename Venue check to Confirm venue, set its description to Call the venue, and make it due Friday.” Finally, “Post the comment Please check the dates on Confirm venue.”
2. “Rename Sandbox to Planning sandbox and change its purpose to Plan the workshop.”
3. “Delete Confirm venue.” Verify the task stays in place until approval. Click Delete task in the proposal card. Repeat with another task and dismiss the card to verify no delete.
4. “Pause the morning brief.” Verify its next run is disabled. Then ask to resume it and verify approval is required. Resume approval is pending.
5. “Create a Library collection called Workshop.” Then “Save a Library draft called Workshop notes in Workshop.” Then “Replace the draft text with Bring notes” and “Publish Workshop notes.” Verify the page stays a draft until you click Publish page.

The task deletion and Library publication approval cards live in the current desktop window session. A priced Factory retry, permission change, and standing-order resume still need their own approval and engine checks.

## Lane B native smoke prompts

Use a disposable Personal Library, connected Factory and test organization. Keep the target view open while sending each prompt. For each approval, check that the view changes only after pressing its card, and try dismissing a second proposal for the same kind of action.

1. **Library:** “Rename Workshop notes to Workshop plan and accept its learned changes.” Then “Move Catering to the Plans topic” and “Ask the Library how long we hold the venue.” Check the page links and the priced Ask card.
2. **Factory:** “What’s on the local Factory floor?” Then “Make a Factory job from the sandbox task,” “Pause the sandbox job” and “Resume it.” Verify the direct Pause receipt and the Resume approval. On a job with a pending proof, ask “Show me the approval for this gate.”
3. **Factory setup:** “Add billing/ to the Factory's protected paths.” Inspect the proposed additions and removals and verify the open Rules view updates after approval.
4. **Settings:** “Make the app dark and use large text.” Then “Set the Worker model to the model I selected and raise my daily limit to $60.” Check each Settings destination and approval separately.
5. **Org:** “Propose inviting bo@example.com to Platform.” Then “Create the Growth team, add Bo, and make Bo its lead.” Confirm the intended organization and target on each card.

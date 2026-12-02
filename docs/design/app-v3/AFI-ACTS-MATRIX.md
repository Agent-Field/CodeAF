# Afi actions coverage matrix

Baseline engine `4e09eb73a5` and desk `4365e5f4b8`. W means reversible write. A means approval required for destructive actions, spending, permission changes, or model changes. Existing scoped tools count as partial until the same user-facing write is verified. Desk additions through `ea3c00effb` are included. NONE means BUILD. RPC labels described as families still need field-level verification. This is the baseline for the requested domains. Additional desktop surfaces such as Canvas, devices and integrations still need enumeration before app-wide parity can be claimed.

## Ask mode

The screen supplies the intent and destination. The listed arguments select a creation proposal in the Desktop Afi conversation. The card applies the displayed draft only when the viewer approves it. The split card uses the existing Personal and organization subtask creation routes.

| Ask intent | Afi tool and arguments | Approval card | Status |
|---|---|---|---|
| project | `work_workstream_propose` | Project card, Create | Existing |
| tasks | `work_task_add`, `approval=true` | Create tasks, with each task and its details | Desk proposal |
| split-task | `work_split_task_propose` | Keep each row or Keep all | Desk and organization task stores |
| job | `work_factory`, `action=create` | Factory job proposal | Existing Backlog creation approval |
| split-job | `work_factory`, `action=split` | Create jobs, with each proposed Backlog job | Factory must support parent lineage |
| order | `work_order`, `action=create`, `approval=true` | Create standing order with schedule, instructions and cap | Desk proposal. Creates a draft that remains switched off |
| pipeline | `work_factory_setup`, `action=create_pipeline` | Create pipeline with ordered steps | Creates a new named pipeline in the Factory library |
| trigger | `work_factory_setup`, `action=create_route` or `action=add_trigger` | Create trigger or Add the trigger | Appends a routing rule or adds an AgentField source trigger |
| crew | `work_crew` | Create crew with name and goal | Personal, through the New crew control |
| team | `work_org`, `action=team_create` | Team creation approval, with any requested members | Existing organization approval, extended to add people |
| chat | `work_chat`, `action=create`, `approval=true` | Create chat with destination | Desk proposal. Creates an empty chat |
| page | `work_library`, `action=draft`, `approval=true` | Create page with collection and draft text | Desk proposal in Personal |
| collection | `work_library`, `action=create_collection`, `approval=true` | Create collection | Desk proposal in Personal |
| role | `work_role` | Create role with instructions and optional budget | Creates a role in the Personal Library |
| skill | `work_skill` | Create skill with description and instructions | Creates a skill in the Personal Library |
| setup | `work_first_day_propose` | First-day card, Create | Existing project and first-plan approval |

## Projects

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create child | workstreamCreate / orgWorkstreamCreate | workstream.create / factory.org_workstream_create | ws_project_create (hosted child); work_workstream_propose (desk approval card) | W |
| Create root or import | workstreamCreate / orgWorkstreamImport | Personal store / factory.org_workstream_import | work_workstream_propose (root creation after approval); work_project_edit import (Personal to org; approval archives source) | W/A |
| Rename, edit purpose or review date | workstreamUpdate / orgWorkstreamUpdate | Personal store / factory.org_workstream_update | work_project_edit (desk name and purpose; review date with feature gate) | W |
| Archive | workstreamUpdate / orgWorkstreamUpdate (archived) | workstream.update / factory.org_workstream_update | work_project_edit archive (approval) | A |
| Restore | workstreamUpdate / orgWorkstreamUpdate (archived=false) | workstream.update / factory.org_workstream_unarchive | work_project_edit restore | W |
| Remove | workstreamDelete / orgWorkstreamDelete | Personal store / factory.org_workstream_delete | work_project_edit delete (approval deletes an empty Personal project or archives an organization project, including one with work) | A |
| Share with members or change owner | orgWorkstreamShares / orgWorkstreamOwner | factory.org_workstream_shares / factory.org_workstream_owner | work_project_edit shares and share (org, approval at displayed revision) | A |

## Tasks

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create | workstreamTaskCreate | Personal task store / factory.org_workstream_task_create | work_task_add (desk); ws_task_create (hosted planning) | W |
| Edit title, body, brief, checklist or dependencies | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update | work_task_do edit (desk title/description, provider-shaped replay); ws_task_update (solo viewer title, body, brief, dependencies, due and checklist) | W |
| Assign owner, person or agent | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update | work_task_do assign_owner (desk person), hand_to / take_back (desk person, Afi, roster agent or Personal project chat; approval if work can start) | W |
| Move state or project | workstreamTaskUpdate / workstreamTaskMoveToSpace | Personal task store / factory.org_workstream_task_update / workstream.tasks.move_to_space | work_task_do move (same-place projects, Personal unfiled and organization My space in both directions); ws_task_update (own-work state subset) | W |
| Change due date or priority | workstreamTaskUpdate | Personal task store / factory.org_workstream_task_update (task patches support due; neither task wire has priority) | work_task_do edit (desk due date); ws_task_update (hosted own-work due date); NONE for priority | W |
| Comment | workstreamTaskComment | Personal task store / factory.org_workstream_task_comment | work_task_do comment (desk, provider-shaped replay); ws_task_comment (hosted scoped) | W |
| Answer Ask | workstreamTaskAnswer | Personal task store / factory.org_workstream_task_answer | ws_ask_answer (approved quote) | W |
| Archive or delete | workstreamTaskUpdate / workstreamTaskDelete | Personal task store / factory.org_workstream_task_update / factory.org_workstream_task_delete | work_task_do delete (desk approval); work_task_do archive (organization task owner with feature, approval) | A |
| Restore | workstreamTaskRestore | Personal task store / factory.org_workstream_task_restore | work_task_do restore (unarchives organization tasks) and restore_deleted (viewer undo within the restore window) | W |
| Start or retry paid work | workstreamTasksStartAll / org task work | task Start/Send back viewer writes / workstream.tasks.start_all / factory.org_workstream_task_work | work_task_do start, send_back and start_all (approval for an agent task or selected plan tasks); Factory jobs use their own write path | A |

## Standing orders

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create draft | ordersCreate / createOrgStandingOrder | orders.create / factory.org_workstream_order_create | work_order create (Personal proposed, organization switched off with per-run cap); ws_order_create (paused draft) | W |
| Edit | ordersAct(change) / editOrgStandingOrder | orders.change / factory.org_workstream_order_update | work_order edit (Personal draft directly; active or paused with approval; organization schedule and instructions with revision-checked approval) | W/A (when it changes spend or permissions) |
| Pause | ordersAct(pause) / updateOrgStandingOrder | orders.pause / factory.org_workstream_order_update | work_order list and pause (Personal and organization, provider-shaped replay); ws_order_pause (private Afi) | W |
| Resume or turn on | ordersAct(resume/ratify) / updateOrgStandingOrder | orders.resume / orders.ratify / factory.org_workstream_order_update | work_order resume (Personal and organization, approval) | A |
| Stop/remove | ordersAct(stop) / updateOrgStandingOrder | orders.stop / orders.not_now / factory.org_workstream_order_update | work_order remove (Personal approval; organization approval switches it off) | A |
| Run now | ordersRun / runOrgStandingOrderNow | orders.run / factory.org_workstream_order_run | work_order run_now (Personal and organization, capped run after approval) | A |

## Agents and chats

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create chat | agentsCreate / chatsCreate / newServerChat | agents.create / chats.create / factory.org_workstream_chat_new | work_chat create (empty Personal project, general and organization-hosted chat in a project or My space); ws_chat_start (hosted planning chat) | W |
| Send or queue a message | agentsSend / chatsSend / agentsQueue / orgWorkstreamAgentSend | agents.send / chats.send / agents.queue / factory.org_workstream_agent_send | work_chat send and queue (Personal project and general, approval); organization-hosted send (approval); NONE for hosted queue | A when it triggers paid work |
| Rename | agentsRename | agents.rename | work_chat rename (Personal project and general); NONE for organization-hosted chat | W |
| Steer or stop | agentsSteer / agentsStop / orgWorkstreamAgentStop | agents.steer / agents.stop / factory.org_workstream_agent_stop | work_chat steer (Personal project and general, approval); stop (general and organization-hosted); NONE for hosted steer or Personal project stop | W/A when it triggers paid work |
| Archive/delete | agentsArchive / agentsDelete | agents.archive / agents.delete | work_chat archive/delete (general, approval); hosted archive (desk mark after approval); NONE for hosted delete or Personal project archive/delete | A |

## Library

| Action | Desk call | Engine endpoint | Afi tool today | Risk |
|---|---|---|---|---|
| Create draft page | knowledgePageCreate | knowledge.pages.create | work_library draft (Personal) | W |
| Edit or rename page | knowledgeEdit / knowledgeRename | knowledge.edit / knowledge.rename | work_library read, edit (drafts and published) and rename (Personal) | W |
| Publish page | knowledgePagePublish | knowledge.pages.publish | work_library publish (Personal, with approval) | A |
| Accept/reject learned | knowledgeReview | knowledge.review | work_library review (Personal; accepted/not_right or Accept all) | W |
| Create collection | knowledgeCollectionCreate | knowledge.collections.create | work_library create_collection (Personal) | W |
| Edit collection topics or move pages | knowledgeTopicsUpdate | knowledge.topics.update | work_library edit_collection (Personal; topic rename and page moves within the collection) | W |
| Move a page to another collection | knowledgePageMove | knowledge.pages.move | work_library move (Personal; the same page keeps its id, words, history and published state) | W |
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
| Edit pipeline or triggers | factoryPipelineCopySet / factoryPipelineCopyClear / factoryPipelinePr / factoryRoutesSet / factoryAgentFieldAddTrigger | factory pipeline edit RPCs / factory.pipeline_copy_clear / factory.pipeline_pr / factory.routes_set / factory.agentfield_add_trigger | work_factory_setup set_pipeline (Factory copy), open_pipeline_pr (open one, or add a commit to an open one with `pr`), clear_pipeline, set_routes (which changes and removes routing rules) and add_trigger (approval); NONE for toggling or removing an AgentField trigger, which the engine has no wire for | A for execution changes |
| Edit rules or runners | factoryRulesSet / factoryRunnerSlots / orgAgentRunnerSet | factory.rules_set / factory.runner_slots / org runner RPC | work_factory_setup set_rules (three lists, plan changes, automatic starts, approvers, passes, automatic merges, and budget handling), set_runner_org, set_runner_slots (signed-in machine owner), and set_agent_runner (approval) | A |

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

Desk `96c20906b0` exercises task rename, comment, standing-order list, and pause using synthetic OpenRouter function-call envelopes at the desk tool seam. The fixtures verify dispatch and viewer writes. Native chat still needs a pass to verify model selection, receipt navigation, and open-view refresh. The Personal draft-creation path also has a provider-shaped fixture in desk `88b73d4006`. Desk `3c994bf03b` includes the actions above and verifies sharing with person and team principals, owner exclusion and Private in the tool and approval tests. Lane C adds OpenRouter-shaped replays for organization project removal, Personal task filing, organization standing orders, and general and organization-hosted chats. The mounted hosted-chat checks exercise navigation from Today and the applied approval card.

## Remaining boundaries for this lane

- Task priority has no field in either task patch contract or control in the task editor. Factory job priority is a different object.
- Organization removal uses the viewer archive route and can be undone with Bring back. Permanent organization purge has no desk action. Personal deletion is available for empty projects.
- Tasks move between projects and the viewer’s unfiled space in both Personal and organizations. Organization My space uses the signed-in viewer’s own destination and the revision-checked move. Moving across Personal and an organization remains NO because no native task transfer exists (t-afi-task-cross-place).
- Personal task archive remains NO because the task type, persistence schema and patch have no archive field. Organization task archive uses its existing viewer capability (t-afi-task-personal-archive-store).
- The organization standing-order viewer can stop an order. It has no permanent removal action.
- Hosted chat rename, queue, steer and delete remain NO because the server has no viewer routes for them. Hosted archive uses the existing desk-local mark. Hosted send preserves the viewer’s spend policy.
- Afi organization child-project archive does not yet offer the native dialog’s optional shortcuts to parent files (t-afi-child-archive-files).

## Native smoke prompts

Run these in a disposable project with its task list and project overview open. Confirm the receipt opens the same object and the open view refreshes.

1. “Create a task called Venue check in Sandbox and assign it to me.” Then “Rename Venue check to Confirm venue, set its description to Call the venue, and make it due Friday.” Finally, “Post the comment Please check the dates on Confirm venue.”
2. “Rename Sandbox to Planning sandbox and change its purpose to Plan the workshop.” Then “Set its review date to Friday.” In a disposable organization project, ask to share it with a known team and check the team and role shown in the approval.
3. “Move Confirm venue to Workshop logistics and make me the owner.” Then “Start the Venue plan.” Verify the destination link and the list of tasks in the plan approval. In an organization, try “Archive the finished task Confirm venue” and “Bring it back.”
4. “Create a draft standing order called Morning brief for Sandbox. Every weekday at 9, summarize open tasks.” Verify that it is proposed. Switch it on, then ask “Pause Morning brief” and “Resume Morning brief.” Dismiss the resume card and verify it stays paused.
5. “Create an empty chat named Venue review in Sandbox.” Then “Rename Venue review to Venue follow-up” and “Queue ‘Check the dates’ in Venue follow-up.” Verify that the exact words appear in the card and the message queues only after approval.

These approval cards live in the current desktop window session.

## Lane B native smoke prompts

Use a disposable Personal Library, connected Factory and test organization. Keep the target view open while sending each prompt. For each approval, check that the view changes only after pressing its card, and try dismissing a second proposal for the same kind of action.

1. **Library:** “Rename Workshop notes to Workshop plan and accept its learned changes.” Then “Move Catering to the Plans topic” and “Ask the Library how long we hold the venue.” Check the page links and the priced Ask card.
2. **Factory:** “What’s on the local Factory floor?” Then “Make a Factory job from the sandbox task,” “Pause the sandbox job” and “Resume it.” Verify the direct Pause receipt and the Resume approval. On a job with a pending proof, ask “Show me the approval for this gate.”
3. **Factory setup:** “Add billing/ to the Factory's protected paths.” Inspect the proposed additions and removals and verify the open Rules view updates after approval.
4. **Settings:** “Make the app dark and use large text.” Then “Set the Worker model to the model I selected and raise my daily limit to $60.” Check each Settings destination and approval separately.
5. **Org:** “Propose inviting bo@example.com to Platform.” Then “Create the Growth team, add Bo, and make Bo its lead.” Confirm the intended organization and target on each card.

## Lane C native smoke prompts

Use disposable chats, projects, and orders. Keep the affected view open and confirm each receipt opens the right object.

1. **Organization orders:** “Draft Morning brief at 9 every weekday with a $0.75 cap.” Then ask to turn it on, pause it, edit its schedule and instructions, run it now and remove it. Verify the stop card turns it off and leaves it in the list.
2. **General chat:** “Create a general chat named Venue review and rename it Venue follow-up.” Ask to send, queue and steer with specific words. Approve each card only for the intended chat.
3. **Hosted chat:** In an organization, “Start a chat named Venue review in My space and send ‘Check the dates.’” Open the chat from the receipt and approval card. Verify the text arrives only after approval, then ask to archive it.
4. **Task filing:** In Personal and an organization, “Take Draft out of Workshop.” Open the unfiled task from the receipt, then ask “Put Draft back in Workshop.” Verify both task lists and the destination link.
5. **Organization project removal:** “Remove Old launch from this organization.” Approve the archive and confirm the active list refreshes. Then ask “Bring back Old launch.”

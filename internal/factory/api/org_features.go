package api

// ── WORDS BOTH AN ENGINE AND AN ORGANIZATION'S SERVER SAY ──────────────────
//
// An engine's hello carries one of these words when it forwards the methods;
// an organization's GET /v1/features carries the same word when that server
// answers the routes. A client offers the capability on a connection when
// both say it: the engine may be newer than the server it is attached to.

const (
	// FeatureOrgActivity is a person's own activity history with read marks
	// kept on the server: GET and POST /v1/profile/activity
	// (factory.org_activity, factory.org_activity_update).
	FeatureOrgActivity = "org_activity"
	// FeatureInboxMarks is For you's marks, one per signed-in person per
	// item, kept on the server: GET and POST /v1/profile/inbox-marks
	// (factory.org_inbox_marks, factory.org_inbox_marks_set). In an engine's
	// hello it also says the engine keeps Personal's marks itself
	// (factory.inbox_marks, factory.inbox_marks_set).
	FeatureInboxMarks = "inbox_marks"
	// FeatureOrgProfileAppearance is a person's own screen name and badge
	// colour: GET and PUT /v1/profile/appearance
	// (factory.org_profile_appearance, factory.org_profile_appearance_set),
	// and screen_name and badge_hue on each person the server lists.
	FeatureOrgProfileAppearance = "org_profile_appearance"
	// FeatureOrgCanvasCommand is one `canvas` command line run in a
	// workstream: POST /v1/workstreams/{id}/canvas/command
	// (factory.org_canvas_command).
	FeatureOrgCanvasCommand = "org_canvas_command"
	// FeatureOrgCanvasReply says that canvas command line takes `doc-reply
	// ID THREAD --text T`: an agent answers a comment on an organization
	// canvas in the comment's own thread, with the comment permission. A
	// server without the word refuses the verb, so a client offers the reply
	// only when hello and the organization's list both say it.
	FeatureOrgCanvasReply = "org_canvas_reply"
	// FeatureOrgCanvasApplyChecked applies edits only at the reviewed canvas
	// sequence: POST /v1/canvases/{id}/ops/checked (factory.org_canvas_apply_checked).
	FeatureOrgCanvasApplyChecked = "org_canvas_apply_checked"
	// FeatureOrgCanvasApplyCheckedSigned also holds a reviewed write to its signed-in author.
	FeatureOrgCanvasApplyCheckedSigned = "org_canvas_apply_checked_signed"
	// FeatureOrgChatPayer is who pays for a chat before anyone types: GET
	// /v1/me/chat-payer (factory.org_chat_payer).
	FeatureOrgChatPayer = "org_chat_payer"
	// FeatureOrgTaskChat is task-linked private runner chats on
	// POST /v1/workstreams/{id}/chats (factory.org_workstream_chat_new).
	FeatureOrgTaskChat = "org_task_chat"
	// FeatureOrgCodingChatProject is the project a chat on the organization's
	// server is filed in: GET and POST /v1/hosted/sessions/{id}/project
	// (factory.org_hosted_project, factory.org_hosted_file) and the coding
	// rows of a project's chat list. A server that lists it keeps that
	// project as one record: a chat started with ?workstream= or moved with
	// POST /v1/resources/session/{id}/move is filed the same way, and every
	// hosted list row's workstream reads it.
	FeatureOrgCodingChatProject = "org_coding_chat_project"
	// FeatureOrgHostedFirstTurnPlace is a hosted chat's wire that holds its
	// first message to the project it was asked for: GET
	// /v1/hosted/sessions/{id}/wire?expect_project=<id> ("" for no project)
	// checks where the chat is filed, under the lock every filing takes, as
	// the first call that starts a turn passes, and refuses that call in the
	// words of [HostedFirstTurnMoved] when the chat is filed anywhere else.
	// The refusal never names where it is. The check holds on the owner's
	// wire and on the wire of a person the chat is shared with alike; there
	// the call must first pass the methods their verbs allow.
	FeatureOrgHostedFirstTurnPlace = "org_hosted_first_turn_place"
	// FeatureOrgHostedCreateKey is a hosted chat create that is safe to send
	// again: POST /v1/hosted/sessions?operation=<key>&client_id=<id> makes
	// one chat for each key of the signed-in caller, answers a repeat with
	// that chat (marked "repeated"), and refuses the key for a create that
	// asks for another project, model or first message
	// ([HostedCreateKeyReused]). Keys are kept for seven days.
	FeatureOrgHostedCreateKey = "org_hosted_create_key"
	// FeatureOrgFactorySpend is the organization's Factory ledger: GET
	// /v1/factory/spend, /spend/jobs/{job} and /spend/top
	// (factory.org_factory_spend, factory.org_factory_spend_job,
	// factory.org_factory_spend_top). A server lists it only where the
	// Factory's model door is on, because the routes exist nowhere else.
	FeatureOrgFactorySpend = "org_factory_spend"
	// FeatureOrgPageCommentVerb is passage comments on a project's pages
	// with the comment verb (factory.org_workstream_page_comment and
	// _page_comment_reply need comment, not edit; _page_comment_resolve is
	// allowed to the person who started the thread with comment, and to
	// anyone with edit). A server without it refuses a commenter 403, so a
	// client offers commenting to a role without edit only when hello and the
	// organization's list both say it.
	FeatureOrgPageCommentVerb = "org_page_comment_verb"
	// FeatureOrgRenameManage is a project whose new name takes the manage
	// verb: PATCH /v1/workstreams/{id} (factory.org_workstream_update) with a
	// name that differs from the one kept needs manage, and a patch of the
	// name alone needs manage and not edit; purpose and appearance still take
	// edit. A server without it renames for edit, so a client gates Rename
	// on manage only where hello and the organization's list both say it.
	FeatureOrgRenameManage = "org_rename_manage"
	// FeatureOrgWorkstreamReopen is a project marked done taken back to the
	// stage it had before: POST /v1/workstreams/{id}/reopen
	// (factory.org_workstream_reopen), for whoever may change its stage, the
	// same people who may mark it done. A server with it keeps that stage
	// when a PATCH marks the project done; one marked done before goes back
	// to building. An older server answers 404, so a client offers Reopen
	// only where hello and the organization's list both say this word.
	FeatureOrgWorkstreamReopen = "org_workstream_reopen"
	// FeatureOrgTaskReview is review before done: where a project's rule
	// (accepts_agent_work) has the owner accept Afi's work, Afi's done on a
	// task becomes an Ask to its owner whose id starts ask_review_, with
	// Accept, Send back (with words) and Take it over, answered by POST
	// /v1/workstreams/{id}/tasks/{tid}/answer (factory.org_workstream_task_answer);
	// only Accept makes the task done. While the review is open a plain done,
	// a change of who does it, clearing the Ask (ask null) or putting another
	// question in its place is refused 403, and Send back is refused while
	// another question on the task is open. An automation's runs are never
	// reviewed. An older server marks Afi's work done at once, so a client
	// draws the review and its answers only where hello and the
	// organization's list both say this word.
	FeatureOrgTaskReview = "org_task_review"
	// FeatureOrgTaskStewards is a steward's controls on a project's tasks:
	// whoever looks after the project reorders a task someone else owns and
	// sets its due date and milestone (PATCH waiting_on, due, group), marks a
	// task done for the person doing it with a reason (PATCH state done with
	// state_reason, required), and gives a task a new owner (POST
	// /v1/workstreams/{id}/tasks/{tid}/transfer). An older server refuses the
	// first two to anyone but the task's owner (403), and a transfer to
	// anyone but the owner or an organization operator who looks after the
	// project, so a client offers them to a steward only where hello and the
	// organization's list both say this word.
	FeatureOrgTaskStewards = "org_task_stewards"
	// FeatureOrgPageSuggestComment is a suggested edit made by a person with
	// the comment verb: POST /v1/workstreams/{id}/pages/{pid}/suggestions
	// (factory.org_workstream_page_suggest) keeps a find/replace suggestion
	// on the page with the caller as its author, and PATCH
	// /v1/workstreams/{id}/suggestions/{sid}
	// (factory.org_workstream_suggestion_update) lets that author withdraw it
	// (mark its proposed edits "dropped") with comment; keeping or dropping
	// anyone else's still takes edit.
	FeatureOrgPageSuggestComment = "org_page_suggest_comment"
	// FeatureOrgPageFormat is a page format gate: every organization project
	// page carries format (1 until raised, only ever rising, 1 or 2), raised
	// with POST /v1/workstreams/{id}/pages/{pid}/format
	// (factory.org_workstream_page_format). A client declares the format its
	// editor knows on the live document's read, updates and snapshots and on
	// a version's save and restore; a write declared below the page's format
	// is refused 403 with reason page_format ([PageFormatRefusal]), and a read
	// declared below it answers can_edit false. Pages, document reads and
	// version answers carry format. An older server takes no format (it
	// refuses one on a version's save or restore, 422), and an older engine
	// drops it, so a client sends it only where hello and the organization's
	// list both say this word.
	FeatureOrgPageFormat = "org_page_format"
	// FeatureOrgPageTaskRead is per-page task context sharing and the
	// project.task_context read. Changes use the page's own revision.
	FeatureOrgPageTaskRead = "org_page_task_read"
)

// HostedFirstTurnMoved is the exact sentence a hosted chat's wire refuses a
// first message with when the chat is no longer filed where the message was
// asked to go (FeatureOrgHostedFirstTurnPlace). It never says where it is.
const HostedFirstTurnMoved = "This chat was moved since this message was written. Nothing was sent to it."

// HostedCreateKeyReused is the exact sentence a keyed hosted chat create is
// refused with when its key already made a chat for another request
// (FeatureOrgHostedCreateKey).
const HostedCreateKeyReused = "This start already made a different chat. Start over to make a new one."

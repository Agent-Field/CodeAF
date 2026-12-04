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
	// FeatureOrgChatPayer is who pays for a chat before anyone types: GET
	// /v1/me/chat-payer (factory.org_chat_payer).
	FeatureOrgChatPayer = "org_chat_payer"
	// FeatureOrgCodingChatProject is the project a chat on the organization's
	// server is filed in: GET and POST /v1/hosted/sessions/{id}/project
	// (factory.org_hosted_project, factory.org_hosted_file) and the coding
	// rows of a project's chat list. A server that lists it keeps that
	// project as one record: a chat started with ?workstream= or moved with
	// POST /v1/resources/session/{id}/move is filed the same way, and every
	// hosted list row's workstream reads it.
	FeatureOrgCodingChatProject = "org_coding_chat_project"
	// FeatureOrgFactorySpend is the organization's Factory ledger: GET
	// /v1/factory/spend, /spend/jobs/{job} and /spend/top
	// (factory.org_factory_spend, factory.org_factory_spend_job,
	// factory.org_factory_spend_top). A server lists it only where the
	// Factory's model door is on, because the routes exist nowhere else.
	FeatureOrgFactorySpend = "org_factory_spend"
)

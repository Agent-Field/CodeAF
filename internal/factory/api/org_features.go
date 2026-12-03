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
)

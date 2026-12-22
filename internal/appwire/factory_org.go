package appwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── AN ORGANIZATION'S TEAMS AND WORKSTREAMS ─────────────────────────────────
//
// An organization is one `codeaf factory serve` server. Its teams (groups of
// people) and its workstreams live on that server and nowhere else: this
// engine keeps no copy, so every factory.team_* and factory.org_workstream*
// method below is one request to the attached connection, made with the
// caller's existing session, and the server's answer comes back in the typed
// shape the server speaks. Nothing here decides who may see or change what;
// the server does, and its refusal is passed on with its status kept: 403 is
// forbidden, 409 is conflict, and 412 (a workstream changed since its rev was
// read) is conflict with the reason "stale".
//
// THE APP NEVER CHOOSES A PATH. Each method builds its one route here from
// checked ids, so an id cannot climb out of its segment and no method forwards
// an arbitrary path or body. The engine's half ([FactoryOrg]) only carries a
// built request to a connection.
//
// An engine that serves them says "org_teams" and "org_workstreams" in hello,
// and "org_roles" when shares carry people and roles and a workstream can be
// private (factory.org_workstream_shares takes shares, owner, private, rev).
// Whether ONE organization's server has the routes is its own answer: an older
// server's 404 is passed on as not_found.

// The hello words, exactly as the desk reads them.
const (
	FeatureOrgTeams       = "org_teams"
	FeatureOrgWorkstreams = "org_workstreams"
	FeatureOrgRoles       = "org_roles"
	// FeatureOrgWorkstreamsArchived says factory.org_workstreams takes
	// archived: an older engine drops the word and answers only live rows, so
	// the desk counts and lists the archive from the server only where hello
	// says this.
	FeatureOrgWorkstreamsArchived = "org_workstreams_archived"
	// FeatureOrgRenameManage says the server behind factory.org_workstream_update
	// renames a project only for the manage verb (api.FeatureOrgRenameManage).
	// Only the server changed: a client gates Rename on manage where hello and
	// the server's features both say this word, and on edit elsewhere.
	FeatureOrgRenameManage = api.FeatureOrgRenameManage
	// FeatureOrgWorkstreamReopen says this engine forwards
	// factory.org_workstream_reopen: a project marked done goes back to the
	// stage it had (api.FeatureOrgWorkstreamReopen). A client offers Reopen
	// where hello and the server's features both say this word.
	FeatureOrgWorkstreamReopen = api.FeatureOrgWorkstreamReopen
	// FeatureOrgTaskReview says this engine forwards a task's review before
	// done: Afi's done waits for its owner's Accept, Send back or Take it over
	// (api.FeatureOrgTaskReview). A client draws the review where hello and
	// the server's features both say this word.
	FeatureOrgTaskReview = api.FeatureOrgTaskReview
	// FeatureOrgTaskStewards says this engine forwards a steward's controls on
	// tasks: order, due and milestone, done for someone with a reason, and a
	// new owner (api.FeatureOrgTaskStewards). A client offers them to a
	// steward where hello and the server's features both say this word.
	FeatureOrgTaskStewards = api.FeatureOrgTaskStewards
)

// OrgRequest is one built request to an organization's server: the method,
// the route (already escaped), the JSON body if any, and the rev a guarded
// write sends as If-Match.
type OrgRequest struct {
	Method       string
	Path         string
	Body         any
	IfMatch      string
	TaskCrewDoer bool
	// IdempotencyKey, when set, is sent as Idempotency-Key so a POST that is
	// sent again answers what it answered the first time (spend, once).
	IdempotencyKey string
	// RawBody is sent as it is, typed ContentType, instead of Body as JSON
	// (a canvas asset's bytes).
	RawBody     []byte
	ContentType string
	// MaxAnswer is the most the answer may be; zero is the carrier's usual
	// bound. A canvas's snapshot or op log, or an asset, may be larger.
	MaxAnswer int64
	// Timeout allows a quoted model call to outlive a regular server request.
	Timeout time.Duration
}

// FactoryOrg is the engine's half: carry req to the connection id with the
// session held for it, decode a 2xx answer into out (nil for a 204), and turn
// a refusal into the wire error described above.
type FactoryOrg interface {
	FactoryOrgCall(ctx context.Context, id string, req OrgRequest, out any) error
}

// ── the wire types (the server's contract, field for field) ────────────────

// OrgTeam is one team: a group of people in the organization.
type OrgTeam struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Members   []string `json:"members"`
	CreatedAt string   `json:"created_at,omitempty"`
	UpdatedAt string   `json:"updated_at,omitempty"`
	// CreatedBy, Description and Lead (hello "org_team_about"): who made the
	// team, its one line, and the member who leads it.
	CreatedBy   string `json:"created_by,omitempty"`
	Description string `json:"description,omitempty"`
	Lead        string `json:"lead,omitempty"`
	// Intake is where requests to the team land; absent is none. Hello
	// org_team_intake.
	Intake *OrgTeamIntake `json:"intake,omitempty"`
}

// OrgTeamAboutParams sets one team's description and lead (factory.team_about_set).
type OrgTeamAboutParams struct {
	OrgConn
	Team        string `json:"team"`
	Description string `json:"description"`
	Lead        string `json:"lead"`
}

// OrgTeams is factory.teams's answer: every team in the organization.
type OrgTeams struct {
	Teams []OrgTeam `json:"teams"`
}

// OrgOwner is a workstream's one owner, a person (by handle) or a team.
type OrgOwner struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// OrgShare gives one person (handle) or team (id) a role on a workstream:
// view, comment, edit or full.
type OrgShare struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Role string `json:"role"`
}

// OrgWorkstreamSummary is a workstream as a list shows it. MyRole is the
// caller's role; "" is the operator's name-only row for someone's private
// workstream, whose content the server answers 404.
type OrgWorkstreamSummary struct {
	// Glyph and Color are the project's saved mark choices, when set.
	Glyph      string     `json:"glyph,omitempty"`
	Color      string     `json:"color,omitempty"`
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Stage      string     `json:"stage"`
	ReviewOn   string     `json:"review_on,omitempty"`
	Owner      OrgOwner   `json:"owner"`
	SharedWith []string   `json:"shared_with"`
	Shares     []OrgShare `json:"shares"`
	Private    bool       `json:"private"`
	Space      bool       `json:"space,omitempty"`
	MyRole     string     `json:"my_role"`
	// MyVerbs are what MyRole lets the caller do here (the server's
	// my_verbs); absent from an older server.
	MyVerbs    []string `json:"my_verbs,omitempty"`
	NeedsYou   int      `json:"needs_you"`
	Merged     int      `json:"merged"`
	Total      int      `json:"total"`
	UpdatedAt  string   `json:"updated_at,omitempty"`
	ArchivedAt string   `json:"archived_at,omitempty"`
	Rev        int      `json:"rev"`
	// Parent, Steward and MySteward are its structure
	// (factory_org_structure.go): the workstream it sits inside, who looks
	// after it, and whether that is the caller.
	Parent    string          `json:"parent,omitempty"`
	Steward   *OrgRulesPerson `json:"steward,omitempty"`
	MySteward bool            `json:"my_steward,omitempty"`
}

// OrgPage is one page of a workstream.
type OrgPage struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Parent     string `json:"parent,omitempty"`
	BodyMD     string `json:"body_md"`
	Kind       string `json:"kind"`
	UpdatedAt  string `json:"updated_at,omitempty"`
	UpdatedBy  string `json:"updated_by,omitempty"`
	ReadByJobs *bool  `json:"read_by_jobs,omitempty"`
	// Rev is the page's own rev, which factory.org_workstream_page_update is
	// guarded by.
	Rev int `json:"rev,omitempty"`
	// Format is the page's format (FeatureOrgPageFormat): the newest editor
	// schema its live document may hold, 1 until raised. Absent from an
	// older server, which has only 1. The server keeps it: a patch of the
	// pages never changes it.
	Format int `json:"format,omitempty"`
}

// OrgDecision is one decision a workstream keeps.
type OrgDecision struct {
	// Provenance survives the bridge so a decision keeps its question, answer and people distinct.
	ByName     string          `json:"by_name,omitempty"`
	From       json.RawMessage `json:"from,omitempty"`
	ReplacedBy string          `json:"replaced_by,omitempty"`
	ChangedBy  json.RawMessage `json:"changed_by,omitempty"`
	ChangedAt  string          `json:"changed_at,omitempty"`
	ID         string          `json:"id"`
	Text       string          `json:"text"`
	State      string          `json:"state"`
	At         string          `json:"at,omitempty"`
	By         string          `json:"by,omitempty"`
}

// OrgSource is one thing a workstream draws on.
type OrgSource struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Ref   string `json:"ref"`
	Title string `json:"title"`
}

// OrgWorkstream is one workstream whole. GoAheads are the server's go-aheads
// for it, each kept exactly as the server sent it.
type OrgWorkstream struct {
	TaskHeadings []string `json:"task_headings,omitempty"`
	OrgWorkstreamSummary
	Purpose   string            `json:"purpose"`
	ReviewOn  string            `json:"review_on,omitempty"`
	Pages     []OrgPage         `json:"pages"`
	Decisions []OrgDecision     `json:"decisions"`
	Sources   []OrgSource       `json:"sources"`
	Links     []string          `json:"links"`
	GoAheads  []json.RawMessage `json:"go_aheads"`
	// Jobs are the factory jobs on that server that belong to it.
	Jobs []int `json:"jobs"`
	// BudgetUSD is what it may spend (absent: no budget); SpendUSD what has
	// been posted against it.
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	SpendUSD  float64  `json:"spend_usd,omitempty"`
	CreatedBy string   `json:"created_by,omitempty"`
	// Driver is who drives its agent now (factory_org_runner.go); absent
	// when nobody does.
	Driver *OrgWorkstreamDriver `json:"driver,omitempty"`
	// People are its persons and teams, and Rules how it runs; an older
	// server answers neither.
	People []OrgMember         `json:"people,omitempty"`
	Rules  *OrgWorkstreamRules `json:"rules,omitempty"`
	// RuleSuggestion is Afi's suggestion to loosen the ask rule, for the
	// steward, when more than ten Asks wait here.
	RuleSuggestion *OrgRuleSuggestion `json:"rule_suggestion,omitempty"`
}

// OrgWorkstreams is factory.org_workstreams's answer: those visible to the
// caller, newest first.
type OrgWorkstreams struct {
	Workstreams []OrgWorkstreamSummary `json:"workstreams"`
}

// OrgWorkstreamShared is factory.org_workstream_shares's answer: the
// workstream as it is now and the linked ones that were shared with it.
type OrgWorkstreamShared struct {
	Workstream OrgWorkstream `json:"workstream"`
	AlsoShared []string      `json:"also_shared"`
}

// OrgSharePreview is what include_linked would add.
type OrgSharePreview struct {
	Linked []OrgWorkstreamSummary `json:"linked"`
}

// ── params ─────────────────────────────────────────────────────────────────

// OrgConn names the organization's factory connection. Connection is the
// contract's word; factory, the word every older factory.* method takes, is
// read when connection is absent so neither spelling is a trap.
type OrgConn struct {
	Connection   string `json:"connection"`
	Factory      string `json:"factory,omitempty"`
	TaskCrewDoer bool   `json:"task_crew_doer,omitempty"`
}

// OrgWorkstreamsParams is factory.org_workstreams's ask. Archived asks for the
// archived rows as well as the live ones (`?archived=1`): every list reader
// leaves it off, so an archived workstream never reappears among the live
// ones, and only the Archived list sets it.
type OrgWorkstreamsParams struct {
	OrgConn
	Archived bool `json:"archived,omitempty"`
}

func (c OrgConn) taskCrewDoer() bool { return c.TaskCrewDoer }

func (c OrgConn) id() (string, error) {
	id := strings.TrimSpace(c.Connection)
	if id == "" {
		id = strings.TrimSpace(c.Factory)
	}
	if id == "" {
		return "", Errorf(CodeBadParams, "connection is required")
	}
	return id, nil
}

// OrgTeamCreateParams names a new team.
type OrgTeamCreateParams struct {
	OrgConn
	Name string `json:"name"`
}

// OrgTeamRenameParams renames one team.
type OrgTeamRenameParams struct {
	OrgConn
	Team string `json:"team"`
	Name string `json:"name"`
}

// OrgTeamParams names one team.
type OrgTeamParams struct {
	OrgConn
	Team string `json:"team"`
}

// OrgTeamMemberParams names one person in one team.
type OrgTeamMemberParams struct {
	OrgConn
	Team   string `json:"team"`
	Handle string `json:"handle"`
}

// OrgTeamIntake is a team's intake: an open workstream the team owns, and
// the member who receives requests ("" is that workstream's own receiver).
type OrgTeamIntake struct {
	Workstream string `json:"workstream"`
	Receiver   string `json:"receiver,omitempty"`
	// Review holds each request for the team's lead (else its receiver) to
	// take or turn down. Hello org_team_intake_review.
	Review bool `json:"review,omitempty"`
}

// OrgTeamIntakeParams sets a team's intake; an empty workstream ends it.
type OrgTeamIntakeParams struct {
	OrgConn
	Team       string `json:"team"`
	Workstream string `json:"workstream"`
	Receiver   string `json:"receiver,omitempty"`
	Review     bool   `json:"review,omitempty"`
}

// OrgTeamRequestParams sends a request to a team, as
// factory.org_workstream_request does into a workstream.
type OrgTeamRequestParams struct {
	OrgConn
	Team     string `json:"team"`
	Title    string `json:"title"`
	Request  string `json:"request,omitempty"`
	FromWS   string `json:"from_ws,omitempty"`
	FromTask string `json:"from_task,omitempty"`
	WordsBy  string `json:"words_by,omitempty"`
}

// OrgWorkstreamParams names one workstream.
type OrgWorkstreamParams struct {
	OrgConn
	ID string `json:"id"`
}

// OrgWorkstreamNew is a workstream to make. Owner left out is the caller.
type OrgWorkstreamNew struct {
	Name      string        `json:"name"`
	Private   bool          `json:"private,omitempty"`
	Purpose   string        `json:"purpose,omitempty"`
	Stage     string        `json:"stage,omitempty"`
	Owner     *OrgOwner     `json:"owner,omitempty"`
	Pages     []OrgPage     `json:"pages,omitempty"`
	Decisions []OrgDecision `json:"decisions,omitempty"`
	Sources   []OrgSource   `json:"sources,omitempty"`
	Links     []string      `json:"links,omitempty"`
	// Parent makes it inside that top-level workstream, with its people and
	// a copy of its rules unless Rules is sent.
	Parent string              `json:"parent,omitempty"`
	Rules  *OrgWorkstreamRules `json:"rules,omitempty"`
}

// OrgWorkstreamCreateParams is factory.org_workstream_create's request.
type OrgWorkstreamCreateParams struct {
	OrgConn
	OrgWorkstreamNew
}

// OrgWorkstreamPatch is any subset of a workstream's fields. A list sent
// replaces the list kept, and [] empties it; a field left out is unchanged.
type OrgWorkstreamPatch struct {
	FoldInto string  `json:"fold_into,omitempty"`
	Unfold   string  `json:"unfold,omitempty"`
	Name     *string `json:"name,omitempty"`
	Purpose  *string `json:"purpose,omitempty"`
	Stage    *string `json:"stage,omitempty"`
	// ReviewOn sets the review day (YYYY-MM-DD); "" clears it. Hello
	// feature workstream_review_on.
	ReviewOn  *string        `json:"review_on,omitempty"`
	Pages     *[]OrgPage     `json:"pages,omitempty"`
	Decisions *[]OrgDecision `json:"decisions,omitempty"`
	Sources   *[]OrgSource   `json:"sources,omitempty"`
	Links     *[]string      `json:"links,omitempty"`
	// BudgetUSD sets what it may spend; a negative number clears it.
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	// Rules replace its rules whole and Steward hands it on; only its
	// steward sends either. Parent moves it inside a top-level workstream,
	// or "" to the top.
	Rules   *OrgWorkstreamRules `json:"rules,omitempty"`
	Steward *string             `json:"steward,omitempty"`
	Parent  *string             `json:"parent,omitempty"`
}

// OrgWorkstreamUpdateParams is a patch guarded by the rev it was read at.
type OrgWorkstreamUpdateParams struct {
	OrgConn
	ID  string `json:"id"`
	Rev int    `json:"rev"`
	OrgWorkstreamPatch
}

// WorkstreamAppearanceSetParams replaces the saved glyph and color at Rev.
type WorkstreamAppearanceSetParams struct {
	OrgConn
	WorkstreamID string  `json:"workstream_id"`
	Rev          int     `json:"rev"`
	Glyph        *string `json:"glyph"`
	Color        *string `json:"color"`
}

// OrgWorkstreamOwnerParams hands a workstream to a person or a team.
type OrgWorkstreamOwnerParams struct {
	OrgConn
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Owner string `json:"owner"`
}

// OrgWorkstreamSharesParams sets who a workstream is shared with, in one save
// on the server: Shares (people and teams with roles) when sent, else Teams
// (each as edit, the older call); Owner and Private when sent; Rev, when sent,
// must be the rev read or the call is a stale conflict. Expect, when sent
// (FeatureOrgSharesExpect), holds the whole save to grants on the workstream,
// as a batch's expect does (without share): one that no longer holds is a
// stale conflict and nothing is saved.
type OrgWorkstreamSharesParams struct {
	OrgConn
	ID            string            `json:"id"`
	Shares        *[]OrgShare       `json:"shares,omitempty"`
	Teams         []string          `json:"teams"`
	Owner         *OrgOwner         `json:"owner,omitempty"`
	Private       *bool             `json:"private,omitempty"`
	Rev           *int              `json:"rev,omitempty"`
	IncludeLinked bool              `json:"include_linked"`
	Expect        []api.GrantExpect `json:"expect,omitempty"`
}

// OrgWorkstreamSharePreviewParams asks what sharing with teams would add.
type OrgWorkstreamSharePreviewParams struct {
	OrgConn
	ID     string     `json:"id"`
	Teams  []string   `json:"teams"`
	Shares []OrgShare `json:"shares,omitempty"`
}

// OrgWorkstreamPackage is a Personal workstream moving into the organization,
// once: the workstream without id, rev, owner or shares, and the id it had on
// this computer.
type OrgWorkstreamPackage struct {
	To          string            `json:"to,omitempty"`
	Files       []json.RawMessage `json:"files,omitempty"`
	Tasks       []json.RawMessage `json:"tasks,omitempty"`
	TaskEvents  []json.RawMessage `json:"task_events,omitempty"`
	FromLocalID string            `json:"from_local_id"`
	Name        string            `json:"name"`
	Stage       string            `json:"stage,omitempty"`
	Purpose     string            `json:"purpose,omitempty"`
	Pages       []OrgPage         `json:"pages,omitempty"`
	Decisions   []OrgDecision     `json:"decisions,omitempty"`
	Sources     []OrgSource       `json:"sources,omitempty"`
	Links       []string          `json:"links,omitempty"`
	GoAheads    []json.RawMessage `json:"go_aheads,omitempty"`
	NeedsYou    int               `json:"needs_you,omitempty"`
	Merged      int               `json:"merged,omitempty"`
	Total       int               `json:"total,omitempty"`
	CreatedBy   string            `json:"created_by,omitempty"`
	UpdatedAt   string            `json:"updated_at,omitempty"`
	ArchivedAt  string            `json:"archived_at,omitempty"`
}

// OrgWorkstreamImportParams is factory.org_workstream_import's request.
type OrgWorkstreamImportParams struct {
	OrgConn
	OrgWorkstreamPackage
}

// ── checks ─────────────────────────────────────────────────────────────────

// orgSegment is an id fit to be one path segment (and one item of a comma
// list): plain, at most 128 bytes, nothing that ends or escapes a segment.
func orgSegment(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", Errorf(CodeBadParams, "%s is required", field)
	}
	if !plainText(value, 128) || strings.ContainsAny(value, "/\\?#%, ") || value == "." || value == ".." {
		return "", Errorf(CodeBadParams, "%s is not an id this organization gave", field)
	}
	return value, nil
}

// orgHandle is a GitHub handle, with or without its @.
func orgHandle(value string) (string, error) {
	h := strings.TrimPrefix(strings.TrimSpace(value), "@")
	if h == "" || len(h) > 39 {
		return "", Errorf(CodeBadParams, "handle must be a GitHub handle")
	}
	for _, r := range h {
		if !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return "", Errorf(CodeBadParams, "handle must be a GitHub handle")
		}
	}
	return h, nil
}

// orgName is a team's or workstream's name: one line of at most 200 bytes.
func orgName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !plainText(value, 200) {
		return "", Errorf(CodeBadParams, "name is required: one line of at most 200 characters")
	}
	return value, nil
}

func orgTeamList(teams []string) ([]string, error) {
	out := make([]string, 0, len(teams))
	for _, t := range teams {
		id, err := orgSegment("teams", t)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// orgShareList checks shares: a person by handle or a team by id, each with
// one of the four roles.
func orgShareList(shares []OrgShare) ([]OrgShare, error) {
	out := make([]OrgShare, 0, len(shares))
	for _, s := range shares {
		var err error
		switch s.Kind {
		case "person":
			s.ID, err = orgHandle(s.ID)
		case "team":
			s.ID, err = orgSegment("shares", s.ID)
		default:
			err = Errorf(CodeBadParams, `a share's kind must be "person" or "team"`)
		}
		if err != nil {
			return nil, err
		}
		switch s.Role {
		case "view", "comment", "edit", "full":
		default:
			return nil, Errorf(CodeBadParams, "a share's role must be view, comment, edit or full")
		}
		out = append(out, s)
	}
	return out, nil
}

func orgWorkstreamPath(id string) (string, error) {
	id, err := orgSegment("id", id)
	if err != nil {
		return "", err
	}
	return "/v1/workstreams/" + url.PathEscape(id), nil
}

func orgTeamPath(team string) (string, error) {
	team, err := orgSegment("team", team)
	if err != nil {
		return "", err
	}
	return "/v1/teams/" + url.PathEscape(team), nil
}

// ── the methods ────────────────────────────────────────────────────────────

func withFactoryOrgFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgTeams)
		hello = withFeature(hello, FeatureAfiSourceAccount)
		hello = withFeature(hello, FeatureOrgTeamSuggest)
		hello = withFeature(hello, FeatureOrgTeamSuggestedProjects)
		hello = withFeature(hello, FeatureOrgTeamCollaboration)
		hello = withFeature(hello, FeatureOrgTeamSpend)
		hello = withFeature(hello, FeatureOrgTeamFollow)
		hello = withFeature(hello, FeatureOrgTeamResourcesGet)
		hello = withFeature(hello, FeatureOrgTeamRules)
		hello = withFeature(hello, FeatureOrgTeamResourcesSet)
		hello = withFeature(hello, FeatureOrgTeamCollections)
		hello = withFeature(hello, FeatureFactoryTeamLead)
		hello = withFeature(hello, FeatureCrewsOrganizeProjectLinks)
		hello = withFeature(hello, FeatureCrewsOrganizeApply)
		hello = withFeature(hello, FeatureAfiBrief)
		hello = withFeature(hello, FeatureAfiAskContext)
		hello = withFeature(hello, FeatureAfiToday)
		hello = withFeature(hello, FeatureAfiGlance)
		hello = withFeature(hello, FeatureAfiGlanceDay)
		hello = withFeature(hello, FeatureAfiGlanceForecast)
		hello = withFeature(hello, FeatureAfiBriefPreview)
		hello = withFeature(hello, FeatureAfiMailToday)
		hello = withFeature(hello, FeatureAfiTodayCapture)
		hello = withFeature(hello, FeatureAfiSources)
		hello = withFeature(hello, FeatureAfiSourceConnections)
		hello = withFeature(hello, FeatureAfiCalendarEventWords)
		hello = withFeature(hello, FeatureOrgMessages)
		hello = withFeature(hello, FeatureOrgAgentsAsk)
		hello = withFeature(hello, FeatureOrgLinkUnfurl)
		hello = withFeature(hello, FeatureOrgLinkPolicy)
		if _, ok := e.(FactoryOrgReadScoper); ok {
			for _, feature := range []string{FeatureOrgTeamTeammates, FeatureOrgReferenceSummary,
				FeatureOrgPeopleSearch, FeatureOrgMentionCandidates, FeatureOrgPersonAskSummary} {
				hello = withFeature(hello, feature)
			}
			if _, ok := e.(Tidier); ok {
				hello = withFeature(hello, FeatureOrgSearch)
			}
		}
		hello = withFeature(hello, FeatureOrgPersonTimeZone)
		hello = withFeature(hello, FeatureOrgIdentityLinks)
		hello = withFeature(hello, FeatureCrewsOrganizeFiles)
		hello = withFeature(hello, FeatureOrgKnowledgeRecall)
		hello = withFeature(hello, FeatureOrgKnowledgeRecallWhole)
		hello = withFeature(hello, FeatureKnowledgeRecallRead)
		hello = withFeature(hello, FeatureKnowledgeRecallSpans)
		hello = withFeature(hello, FeatureOrgWorkstreams)
		hello = withFeature(hello, FeatureOrgWorkstreamsArchived)
		hello = withFeature(hello, FeatureOrgRenameManage)
		hello = withFeature(hello, FeatureOrgWorkstreamReopen)
		hello = withFeature(hello, FeatureOrgTaskReview)
		hello = withFeature(hello, FeatureOrgTaskStewards)
		hello = withFeature(hello, "org_workstream_fold_undo")
		hello = withFeature(hello, FeatureOrgRoles)
		hello = withFeature(hello, FeatureOrgAgentRunner)
		hello = withFeature(hello, FeatureOrgAgentServer)
		hello = withFeature(hello, FeatureOrgScope)
		hello = withFeature(hello, FeatureOrgModels)
		hello = withFeature(hello, FeatureOrgMyKeys)
		hello = withFeature(hello, FeatureOrgWorkstreamNesting)
		hello = withFeature(hello, FeatureOrgWorkstreamRules)
		hello = withFeature(hello, FeatureOrgSetup)
		hello = withFeature(hello, FeatureOrgFactoryAttach)
		hello = withFeature(hello, FeatureFactoryJobsResumeAll)
		hello = withFeature(hello, FeatureFactoryProofSendBack)
	}
	return hello
}

func factoryOrgOf(e Engine, name string) (FactoryOrg, error) {
	o, ok := e.(FactoryOrg)
	if _, isFactory := e.(Factory); !ok || !isFactory {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
	}
	return o, nil
}

// orgMethod is one organization method: build checks params into a request,
// and the answer is decoded into R. A request whose answer is a 204 answers R's
// zero value.
func orgMethod[P interface{ id() (string, error) }, R any](name string, build func(P) (OrgRequest, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		o, err := factoryOrgOf(e, name)
		if err != nil {
			return nil, err
		}
		id, err := p.id()
		if err != nil {
			return nil, err
		}
		req, err := build(p)
		if err != nil {
			return nil, err
		}
		if client, ok := any(p).(interface{ taskCrewDoer() bool }); ok {
			req.TaskCrewDoer = client.taskCrewDoer()
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var out R
		if err := o.FactoryOrgCall(ctx, id, req, &out); err != nil {
			return nil, err
		}
		return &out, nil
	})
}

// The answers' lists are lists on the wire, never null.
func (t *OrgTeam) fill() { t.Members = nonNil(t.Members) }
func (s *OrgWorkstreamSummary) fill() {
	s.SharedWith, s.Shares = nonNil(s.SharedWith), nonNil(s.Shares)
}
func (w *OrgWorkstream) fill() {
	w.OrgWorkstreamSummary.fill()
	w.Pages, w.Decisions, w.Sources = nonNil(w.Pages), nonNil(w.Decisions), nonNil(w.Sources)
	w.Links, w.GoAheads, w.Jobs = nonNil(w.Links), nonNil(w.GoAheads), nonNil(w.Jobs)
}

// filled wraps a method so its answer's lists are never null.
func filled[R any](m method, fill func(*R)) method {
	call := m.call
	m.call = func(e Engine, raw json.RawMessage) (any, error) {
		out, err := call(e, raw)
		if r, ok := out.(*R); ok && r != nil {
			fill(r)
		}
		return out, err
	}
	return m
}

func init() {
	team := func(t *OrgTeam) { t.fill() }
	ws := func(w *OrgWorkstream) { w.fill() }
	summaries := func(list []OrgWorkstreamSummary) []OrgWorkstreamSummary {
		for i := range list {
			list[i].fill()
		}
		return nonNil(list)
	}

	methods["factory.teams"] = filled(orgMethod[OrgConn, OrgTeams]("factory.teams", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/teams"}, nil
	}), func(t *OrgTeams) {
		for i := range t.Teams {
			t.Teams[i].fill()
		}
		t.Teams = nonNil(t.Teams)
	})
	methods["factory.team_create"] = filled(orgMethod[OrgTeamCreateParams, OrgTeam]("factory.team_create", func(p OrgTeamCreateParams) (OrgRequest, error) {
		name, err := orgName(p.Name)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/teams", Body: map[string]string{"name": name}}, nil
	}), team)
	methods["factory.team_rename"] = filled(orgMethod[OrgTeamRenameParams, OrgTeam]("factory.team_rename", func(p OrgTeamRenameParams) (OrgRequest, error) {
		path, err := orgTeamPath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		name, err := orgName(p.Name)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPatch, Path: path, Body: map[string]string{"name": name}}, nil
	}), team)
	methods["factory.team_about_set"] = filled(orgMethod[OrgTeamAboutParams, OrgTeam]("factory.team_about_set", func(p OrgTeamAboutParams) (OrgRequest, error) {
		path, err := orgTeamPath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/about", Body: map[string]string{"description": p.Description, "lead": p.Lead}}, nil
	}), team)
	methods["factory.team_delete"] = orgMethod[OrgTeamParams, Empty]("factory.team_delete", func(p OrgTeamParams) (OrgRequest, error) {
		path, err := orgTeamPath(p.Team)
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	})
	member := func(method string) func(OrgTeamMemberParams) (OrgRequest, error) {
		return func(p OrgTeamMemberParams) (OrgRequest, error) {
			path, err := orgTeamPath(p.Team)
			if err != nil {
				return OrgRequest{}, err
			}
			handle, err := orgHandle(p.Handle)
			if err != nil {
				return OrgRequest{}, err
			}
			return OrgRequest{Method: method, Path: path + "/members/" + url.PathEscape(handle)}, nil
		}
	}
	methods["factory.team_member_add"] = filled(orgMethod[OrgTeamMemberParams, OrgTeam]("factory.team_member_add", member(http.MethodPut)), team)
	methods["factory.team_member_remove"] = filled(orgMethod[OrgTeamMemberParams, OrgTeam]("factory.team_member_remove", member(http.MethodDelete)), team)
	methods["factory.team_intake_set"] = filled(orgMethod[OrgTeamIntakeParams, OrgTeam]("factory.team_intake_set", func(p OrgTeamIntakeParams) (OrgRequest, error) {
		path, err := orgTeamPath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		body := map[string]any{}
		ws := strings.TrimSpace(p.Workstream)
		if ws != "" {
			if ws, err = orgSegment("workstream", ws); err != nil {
				return OrgRequest{}, err
			}
		}
		body["workstream"] = ws
		if strings.TrimSpace(p.Receiver) != "" {
			receiver, err := orgHandle(p.Receiver)
			if err != nil {
				return OrgRequest{}, err
			}
			body["receiver"] = receiver
		}
		if p.Review {
			body["review"] = true
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/intake", Body: body}, nil
	}), team)
	methods["factory.team_request"] = orgMethod[OrgTeamRequestParams, OrgRequestSent]("factory.team_request", func(p OrgTeamRequestParams) (OrgRequest, error) {
		path, err := orgTeamPath(p.Team)
		if err != nil {
			return OrgRequest{}, err
		}
		title := strings.TrimSpace(p.Title)
		if title == "" || !plainText(title, 300) {
			return OrgRequest{}, Errorf(CodeBadParams, "title is one line of at most 300 characters")
		}
		if len(p.Request) > orgTaskMost {
			return OrgRequest{}, Errorf(CodeBadParams, "request is at most 16384 bytes")
		}
		body := map[string]string{"title": title, "request": p.Request, "from_ws": p.FromWS, "from_task": p.FromTask}
		if w := strings.TrimSpace(p.WordsBy); w != "" {
			body["words_by"] = w
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/requests", Body: body}, nil
	})
	methods["factory.team_lead_set"] = filled(orgMethod[OrgTeamLeadParams, OrgTeam]("factory.team_lead_set", OrgTeamLeadParams.request), team)

	methods["factory.org_workstreams"] = filled(orgMethod[OrgWorkstreamsParams, OrgWorkstreams]("factory.org_workstreams", func(p OrgWorkstreamsParams) (OrgRequest, error) {
		// The server leaves archived workstreams out unless asked, so an
		// archive lives on the server and survives a restart of the desk.
		if p.Archived {
			return OrgRequest{Method: http.MethodGet, Path: "/v1/workstreams?archived=1"}, nil
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/workstreams"}, nil
	}), func(w *OrgWorkstreams) { w.Workstreams = summaries(w.Workstreams) })
	methods["factory.org_workstream"] = filled(orgMethod[OrgWorkstreamParams, OrgWorkstream]("factory.org_workstream", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path}, err
	}), ws)
	methods["factory.org_workstream_create"] = filled(orgMethod[OrgWorkstreamCreateParams, OrgWorkstream]("factory.org_workstream_create", func(p OrgWorkstreamCreateParams) (OrgRequest, error) {
		name, err := orgName(p.Name)
		if err != nil {
			return OrgRequest{}, err
		}
		body := p.OrgWorkstreamNew
		body.Name = name
		if body.Owner != nil {
			if err := checkOrgOwner(body.Owner); err != nil {
				return OrgRequest{}, err
			}
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/workstreams", Body: body}, nil
	}), ws)
	methods["factory.org_workstream_update"] = filled(orgMethod[OrgWorkstreamUpdateParams, OrgWorkstream]("factory.org_workstream_update", func(p OrgWorkstreamUpdateParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Rev < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required: the rev the workstream was read at")
		}
		if p.ReviewOn != nil {
			day, err := factory.ReviewDay(*p.ReviewOn)
			if err != nil {
				return OrgRequest{}, Errorf(CodeBadParams, "%s", err.Error())
			}
			p.ReviewOn = &day
		}
		if p.Name != nil {
			name, err := orgName(*p.Name)
			if err != nil {
				return OrgRequest{}, err
			}
			p.Name = &name
		}
		return OrgRequest{Method: http.MethodPatch, Path: path, Body: p.OrgWorkstreamPatch, IfMatch: strconv.Itoa(p.Rev)}, nil
	}), ws)
	methods["workstream.appearance.set"] = filled(orgMethod[WorkstreamAppearanceSetParams, OrgWorkstream]("workstream.appearance.set", func(p WorkstreamAppearanceSetParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.WorkstreamID)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Rev < 1 {
			return OrgRequest{}, Errorf(CodeBadParams, "rev is required: the rev the workstream was read at")
		}
		body := map[string]any{"appearance": map[string]*string{"glyph": p.Glyph, "color": p.Color}}
		return OrgRequest{Method: http.MethodPatch, Path: path, Body: body, IfMatch: strconv.Itoa(p.Rev)}, nil
	}), ws)
	methods["factory.org_workstream_delete"] = orgMethod[OrgWorkstreamParams, Empty]("factory.org_workstream_delete", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	})
	methods["factory.org_workstream_owner"] = filled(orgMethod[OrgWorkstreamOwnerParams, OrgWorkstream]("factory.org_workstream_owner", func(p OrgWorkstreamOwnerParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		owner := &OrgOwner{Kind: p.Kind, ID: p.Owner}
		if err := checkOrgOwner(owner); err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/owner", Body: owner}, nil
	}), ws)
	methods["factory.org_workstream_shares"] = filled(orgMethod[OrgWorkstreamSharesParams, OrgWorkstreamShared]("factory.org_workstream_shares", func(p OrgWorkstreamSharesParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		// Only what the app sent is forwarded: teams left out is not "no
		// teams", or a call that only changes the owner would unshare it.
		body := struct {
			Shares        *[]OrgShare       `json:"shares,omitempty"`
			Teams         *[]string         `json:"teams,omitempty"`
			Owner         *OrgOwner         `json:"owner,omitempty"`
			Private       *bool             `json:"private,omitempty"`
			Rev           *int              `json:"rev,omitempty"`
			IncludeLinked bool              `json:"include_linked"`
			Expect        []api.GrantExpect `json:"expect,omitempty"`
		}{Owner: p.Owner, Private: p.Private, Rev: p.Rev, IncludeLinked: p.IncludeLinked}
		// Expect is forwarded only when the app sent it: an older server
		// refuses the field.
		if body.Expect, err = orgGrantExpects(p.Expect); err != nil {
			return OrgRequest{}, err
		}
		switch {
		case p.Shares != nil:
			shares, err := orgShareList(*p.Shares)
			if err != nil {
				return OrgRequest{}, err
			}
			body.Shares = &shares
		case p.Teams != nil:
			teams, err := orgTeamList(p.Teams)
			if err != nil {
				return OrgRequest{}, err
			}
			body.Teams = &teams
		}
		if body.Owner != nil {
			if err := checkOrgOwner(body.Owner); err != nil {
				return OrgRequest{}, err
			}
		}
		return OrgRequest{Method: http.MethodPut, Path: path + "/shares", Body: body}, nil
	}), func(s *OrgWorkstreamShared) {
		s.Workstream.fill()
		s.AlsoShared = nonNil(s.AlsoShared)
	})
	methods["factory.org_workstream_share_preview"] = filled(orgMethod[OrgWorkstreamSharePreviewParams, OrgSharePreview]("factory.org_workstream_share_preview", func(p OrgWorkstreamSharePreviewParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		teams, err := orgTeamList(p.Teams)
		if err != nil {
			return OrgRequest{}, err
		}
		shares, err := orgShareList(p.Shares)
		if err != nil {
			return OrgRequest{}, err
		}
		query := "?teams=" + url.QueryEscape(strings.Join(teams, ","))
		if len(shares) > 0 {
			// The shares being added, with roles, as kind:id:role.
			added := make([]string, 0, len(shares))
			for _, s := range shares {
				added = append(added, s.Kind+":"+s.ID+":"+s.Role)
			}
			query += "&shares=" + url.QueryEscape(strings.Join(added, ","))
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/shares/preview" + query}, nil
	}), func(s *OrgSharePreview) { s.Linked = summaries(s.Linked) })
	methods["factory.org_workstream_import"] = filled(orgMethod[OrgWorkstreamImportParams, OrgWorkstream]("factory.org_workstream_import", func(p OrgWorkstreamImportParams) (OrgRequest, error) {
		name, err := orgName(p.Name)
		if err != nil {
			return OrgRequest{}, err
		}
		if strings.TrimSpace(p.FromLocalID) == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "from_local_id is required: the workstream's id on this computer")
		}
		body := p.OrgWorkstreamPackage
		body.Name = name
		return OrgRequest{Method: http.MethodPost, Path: "/v1/workstreams/import", Body: body}, nil
	}), ws)
}

// checkOrgOwner refuses an owner that is neither a person nor a team, or whose
// id could not be one.
func checkOrgOwner(o *OrgOwner) error {
	switch o.Kind {
	case "person":
		h, err := orgHandle(o.ID)
		if err != nil {
			return Errorf(CodeBadParams, "a person owner is named by their GitHub handle")
		}
		o.ID = h
	case "team":
		id, err := orgSegment("owner", o.ID)
		if err != nil {
			return err
		}
		o.ID = id
	default:
		return Errorf(CodeBadParams, `kind must be "person" or "team"`)
	}
	return nil
}

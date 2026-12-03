package api

// ── An organization's Library (org-space DESIGN §2.1) ──
//
//	GET    /v1/library            every page's title, newest first (no words)
//	GET    /v1/library/{id}       one page with its words
//	POST   /v1/library            a person adds a page: words they wrote, or a file's words (Add to Library)
//	PATCH  /v1/library/{id}       the person who added it, or the operator, changes its title or words
//	DELETE /v1/library/{id}       the person who added it, or the operator, removes it
//
// Everyone in the organization reads every page. Nothing is added except by a
// person's deliberate act.

// The Library's limits, each spelled once and quoted by the refusals.
const (
	OrgLibraryTitleMost = 200
	// OrgLibraryBodyMost is a page's words, in bytes: the desk's Add to
	// Library sends at most this much of a file.
	OrgLibraryBodyMost  = 64000
	OrgLibraryPagesMost = 500
	// A page is filed under a collection and, inside it, a topic: at most
	// OrgLibraryFolderDepth names of at most OrgLibraryFolderNameMost
	// characters each.
	OrgLibraryFolderDepth    = 2
	OrgLibraryFolderNameMost = 80
)

// OrgLibraryPage is one page as the wire carries it. Body is empty in a list.
type OrgLibraryPage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	By    string `json:"by"`
	// ByName is the person's display name, when it is not their handle.
	ByName string `json:"by_name,omitempty"`
	// FromWorkstream and FromName say where it was added from, only to a
	// person who may see that workstream.
	FromWorkstream string `json:"from_workstream,omitempty"`
	FromName       string `json:"from_name,omitempty"`
	// Mine is whether the caller added it; Changeable whether they may change
	// or remove it (theirs, or the operator's).
	Mine       bool   `json:"mine,omitempty"`
	Changeable bool   `json:"changeable,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	// Folder is where the page is filed: its collection, then its topic;
	// empty when it is filed nowhere.
	Folder []string `json:"folder"`
	// Links is how many other pages of the Library this one links to.
	Links int `json:"links"`
	// A page a person adds is published at once. A page learning wrote
	// (Learned) waits in Review (ReviewPending) until the operator accepts
	// it; only the operator sees it meanwhile. The fields are the Personal
	// Library's, said here so the desk reads one shape.
	Learned bool `json:"learned,omitempty"`
	// LearnedFrom names, to the operator only, the records learning read when
	// it wrote the page ("<project> / <chat or job>", "Drive / <file>").
	LearnedFrom          []string `json:"learned_from,omitempty"`
	HasConflict          bool     `json:"has_conflict"`
	ReviewPending        bool     `json:"review_pending"`
	NeedsEditorialUpdate bool     `json:"needs_editorial_update"`
	// Collection is Folder's first name, said alone for a reader that
	// files by collection only; ReviewedBy and ReviewedAt are who last
	// marked its words reviewed (hello org.library.folders).
	Collection string `json:"collection,omitempty"`
	ReviewedBy string `json:"reviewed_by,omitempty"`
	ReviewedAt string `json:"reviewed_at,omitempty"`
}

// OrgLibraryReview is POST /v1/library/{id}/review, the operator's decision
// on a learned page waiting for review: "accepted" publishes it, "not_right"
// drops it.
type OrgLibraryReview struct {
	Decision string `json:"decision"`
}

// OrgLibraryCollectionMost is a collection's name, in characters.
const OrgLibraryCollectionMost = 80

// OrgLibraryList is GET /v1/library.
type OrgLibraryList struct {
	Pages []OrgLibraryPage `json:"pages"`
	// Collections are the folders pages are filed in, by title, each with
	// its page count.
	Collections []OrgLibraryCollection `json:"collections"`
	// Pending is how many learned pages wait in Review; only the operator,
	// who decides them, reads any.
	Pending int `json:"pending"`
}

// OrgLibraryCollection is one collection of the Library. Its id is its title.
type OrgLibraryCollection struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Pages int    `json:"pages"`
}

// OrgLibraryNew is POST /v1/library. With FromWorkstream and FromFile, the
// words are that file's as the person's app read them.
type OrgLibraryNew struct {
	Title          string `json:"title"`
	Body           string `json:"body"`
	FromWorkstream string `json:"from_workstream,omitempty"`
	FromFile       string `json:"from_file,omitempty"`
	// Folder files the page: a collection, then a topic.
	Folder []string `json:"folder,omitempty"`
}

// OrgLibraryPatch is PATCH /v1/library/{id}; an absent field is unchanged.
type OrgLibraryPatch struct {
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
	// Folder refiles the page; an empty one files it nowhere.
	Folder *[]string `json:"folder,omitempty"`
	// Collection files the page under that collection alone ("" unfiles
	// it), for a writer that files by collection only; Folder wins when
	// both are sent. Reviewed marks its words reviewed by the caller, or
	// clears that.
	Collection *string `json:"collection,omitempty"`
	Reviewed   *bool   `json:"reviewed,omitempty"`
}

// OrgLearning is GET and PUT /v1/library/learning: whether the
// organization's Library learns, and from what. Learning is off until the
// operator switches it on, and every learned page waits for review.
type OrgLearning struct {
	On bool `json:"on"`
	// Sources are what learning reads: "chats", "jobs", "drive".
	Sources []string `json:"sources"`
	// Workstreams are the workstreams whose chats learning reads, said to
	// the operator only; a member reads WorkstreamCount.
	Workstreams     []string `json:"workstreams,omitempty"`
	WorkstreamCount int      `json:"workstream_count"`
	// DriveFolder and DriveName are the Drive folder learning reads, said to
	// the operator only; DriveConnected tells a member one is set.
	DriveFolder    string `json:"drive_folder,omitempty"`
	DriveName      string `json:"drive_name,omitempty"`
	DriveConnected bool   `json:"drive_connected"`
	// ReviewFirst is always true: a learned page waits for review before
	// anyone reads it.
	ReviewFirst bool   `json:"review_first"`
	SetBy       string `json:"set_by,omitempty"`
	SetAt       string `json:"set_at,omitempty"`
	// Inputs are what learning would read under this policy, one row per
	// admitted source, said to the operator only: "chats" counts the agent
	// task working conversations of the admitted workstreams (a person's
	// own chats are never read), "jobs" their Factory jobs, "drive" the
	// connected Drive files (none until a Drive is connected).
	Inputs []OrgLearningInput `json:"inputs,omitempty"`
	// Quote is the priced estimate waiting for approval and Run the latest
	// learning run, said to the operator only.
	Quote *OrgLearningQuote `json:"quote,omitempty"`
	Run   *OrgLearningRun   `json:"run,omitempty"`
}

// OrgLearningQuote is POST /v1/library/learning/quote: an estimate, in
// dollars, of reading every admitted input once with the organization's
// model. It is an estimate: the provider's receipt is what is charged, and a
// run never spends past the cap the operator approves.
type OrgLearningQuote struct {
	ID         string  `json:"id"`
	Model      string  `json:"model"`
	Calls      int     `json:"calls"`
	InputBytes int     `json:"input_bytes"`
	CallUSD    float64 `json:"call_usd"`
	TotalUSD   float64 `json:"total_usd"`
	Estimate   bool    `json:"estimate"`
	ExpiresAt  string  `json:"expires_at"`
}

// OrgLearningRunStart is POST /v1/library/learning/run: approve a quote with
// the most the run may spend.
type OrgLearningRunStart struct {
	Quote  string  `json:"quote"`
	CapUSD float64 `json:"cap_usd"`
}

// OrgLearningRun is the latest run; State is running, done or stopped, and
// Reason says why a run stopped (cap_reached, overrun, unconfirmed_receipt,
// model_error, interrupted).
type OrgLearningRun struct {
	Model      string  `json:"model"`
	CapUSD     float64 `json:"cap_usd"`
	SpentUSD   float64 `json:"spent_usd"`
	Calls      int     `json:"calls"`
	CallsTotal int     `json:"calls_total"`
	Pages      int     `json:"pages"`
	State      string  `json:"state"`
	Reason     string  `json:"reason,omitempty"`
	By         string  `json:"by"`
	StartedAt  string  `json:"started_at"`
	FinishedAt string  `json:"finished_at,omitempty"`
}

// OrgLearningInput is one admitted source's eligible count.
type OrgLearningInput struct {
	Source string `json:"source"`
	Count  int    `json:"count"`
}

// OrgLearningSet is PUT /v1/library/learning, the whole policy.
type OrgLearningSet struct {
	On          bool     `json:"on"`
	Sources     []string `json:"sources"`
	Workstreams []string `json:"workstreams,omitempty"`
	// DriveFolder is a Google Drive folder id, required with the "drive"
	// source. The operator connects their Drive first (Afi source "drive").
	DriveFolder string `json:"drive_folder,omitempty"`
}

// OrgLearningWorkstreamsMost bounds the workstreams a policy names.
const OrgLearningWorkstreamsMost = 200

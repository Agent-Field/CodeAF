package afibrain

import "time"

// Kind names a Topic's shape. Each kind has a registered KindSpec (kinds.go).
type Kind string

const (
	KindTravel      Kind = "travel"
	KindMoneyOffer  Kind = "money_offer"
	KindCommitment  Kind = "commitment"
	KindMeetingPrep Kind = "meeting_prep"
	KindExpense     Kind = "expense"
	KindIncident    Kind = "incident"
	KindOpportunity Kind = "opportunity"
	KindGeneric     Kind = "generic"
)

// Class separates the cases Afi tracks from the Pinned Topics that collect them.
type Class string

const (
	ClassCase       Class = "case"
	ClassCollection Class = "collection"
)

// Notify says how loud a collection may be about what it collects.
type Notify string

const (
	NotifyNever Notify = "never"
	NotifyBrief Notify = "brief"
	NotifyPing  Notify = "ping"
)

// CollectRule is a collection's membership rule. Kinds match
// deterministically; Watch is your own sentence ("anything from investors or
// about the round"), matched through triage and backed by a watch Automation.
type CollectRule struct {
	Kinds        []Kind `json:"kinds,omitempty"`
	Watch        string `json:"watch,omitempty"`
	Notify       Notify `json:"notify,omitempty"`
	AutomationID string `json:"automationId,omitempty"`
	// Post makes a "yours" collection post a digest on a schedule.
	Post *PostRule `json:"post,omitempty"`
	// Agent is set on an agent channel ("+ New channel"): the drafted job.
	Agent *AgentJob `json:"agent,omitempty"`
}

// Agent channel jobs.
const (
	JobWatch = "watch"
	JobPost  = "post"
	JobWork  = "work"
)

// AgentJob is what an agent channel does; it is a real Automation underneath
// (trust ladder, budget, run history). The channel header shows
// Job · Sources · Next run · Trust · Spend from it.
type AgentJob struct {
	Sentence     string   `json:"sentence"` // what you asked for, verbatim
	Job          string   `json:"job"`      // watch | post | work
	Summary      string   `json:"summary"`  // one line: "AI news, 5 items"
	Sources      []string `json:"sources"`  // connected sources only
	Missing      []string `json:"missing,omitempty"`
	Schedule     string   `json:"schedule,omitempty"`
	MayAlone     []string `json:"mayAlone,omitempty"` // action types it may do without asking
	BudgetUSD    float64  `json:"budgetUsd"`          // monthly
	AutomationID string   `json:"automationId,omitempty"`
}

// PostRule is a scheduled post Automation: "AI news every weekday at 8, 5 items".
type PostRule struct {
	Schedule string `json:"schedule"` // the Automations schedule spelling
	Prompt   string `json:"prompt"`
	Count    int    `json:"count,omitempty"`
}

// Collection (channel) origins: auto (earned from threads) or agent (made
// with "+ New channel": a real Automation that works inside the channel).
const (
	OriginAuto  = "auto"
	OriginAgent = "agent"
	OriginYours = OriginAgent
)

// Channel rules (owner, option C): a channel is earned by ChannelEarnAfter
// unplaced threads sharing an area within ChannelEarnWindow; Afi opens at
// most one a ChannelEarnEvery and keeps at most MaxAutoChannels. A channel
// with no post for QuietAfter folds into "N quiet".
const (
	ChannelEarnAfter  = 3
	ChannelEarnWindow = 30 * 24 * time.Hour
	ChannelEarnEvery  = 7 * 24 * time.Hour
	MaxAutoChannels   = 8
	QuietAfter        = 30 * 24 * time.Hour
	// Deprecated names kept for the first wave's code.
	AutoCollectAfter  = ChannelEarnAfter
	AutoCollectWindow = ChannelEarnWindow
)

// Post authors and kinds: a Topic's stream (the channel page).
const (
	AuthorAfi = "afi"
	AuthorMe  = "me"

	PostNew     = "new"
	PostDelta   = "delta"
	PostDigest  = "digest"
	PostAsk     = "ask"
	PostResult  = "result"
	PostMessage = "message"
)

// Post is one entry in a Topic's stream. Afi's posts carry a linted Item.
type Post struct {
	Seq     int64     `json:"seq"`
	TopicID string    `json:"topicId"`
	At      time.Time `json:"at"`
	Author  string    `json:"author"`
	Kind    string    `json:"kind"`
	Item    Item      `json:"item"`
}

// Unread reports whether the Topic has a post the person hasn't seen.
func (t Topic) Unread() bool { return t.LastPostSeq > t.SeenSeq }

// Quiet reports whether the Topic has had no post for QuietAfter.
func (t Topic) Quiet(now time.Time) bool {
	return t.LastPostAt == nil || now.Sub(*t.LastPostAt) >= QuietAfter
}

// Member reasons.
const (
	MemberByKind  = "kind"
	MemberByWatch = "watch"
	MemberByYou   = "you"
)

// Owner of a next step: "me", "afi", or an @handle.
const (
	OwnerMe  = "me"
	OwnerAfi = "afi"
)

// Next is the Topic's next step and who owns it.
type Next struct {
	Step  string     `json:"step,omitempty"`
	Owner string     `json:"owner,omitempty"`
	DueAt *time.Time `json:"dueAt,omitempty"`
}

// Fact is one temporal fact. On a Topic it fills a slot ("return",
// "offer"); in semantic memory it is a (subject, predicate, object) triple.
// It is bi-temporal: ValidFrom/ValidTo say when it is true in the world,
// RecordedAt/InvalidAt say when Afi learned and retracted it. A superseded
// fact keeps its row with InvalidAt and SupersededBy set; it is history.
type Fact struct {
	ID           string     `json:"id"`
	Scope        Scope      `json:"scope"`
	TopicID      string     `json:"topicId,omitempty"`
	Slot         string     `json:"slot,omitempty"`
	Subject      string     `json:"subject,omitempty"`
	Predicate    string     `json:"predicate,omitempty"`
	Value        string     `json:"value"`
	ValidFrom    *time.Time `json:"validFrom,omitempty"`
	ValidTo      *time.Time `json:"validTo,omitempty"`
	RecordedAt   time.Time  `json:"recordedAt"`
	InvalidAt    *time.Time `json:"invalidAt,omitempty"`
	SupersededBy string     `json:"supersededBy,omitempty"`
	Confidence   float64    `json:"confidence"`
	SourceSignal string     `json:"sourceSignal,omitempty"`
	Origin       string     `json:"origin"` // user | inferred | migrated | answer
}

// Fact origins.
const (
	OriginUser     = "user"
	OriginInferred = "inferred"
	OriginMigrated = "migrated"
	OriginAnswer   = "answer"
)

// Current reports whether the fact is the live value (not superseded or retracted).
func (f Fact) Current() bool { return f.InvalidAt == nil && f.SupersededBy == "" }

// Topic is one case Afi is tracking. Its Status is ONE line of current truth,
// composed from current facts only.
type Topic struct {
	ID         string     `json:"id"`
	Scope      Scope      `json:"scope"`
	Owner      string     `json:"owner"`
	Kind       Kind       `json:"kind"`
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	State      TopicState `json:"state"`
	Status     []Segment  `json:"status"`
	Facts      []Fact     `json:"facts"`
	Next       Next       `json:"next"`
	DeadlineAt *time.Time `json:"deadlineAt,omitempty"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	Importance Importance `json:"importance"`
	Sources    []Link     `json:"sources,omitempty"`
	Asks       []string   `json:"asks,omitempty"`
	Results    []string   `json:"results,omitempty"`
	Follows    string     `json:"follows,omitempty"` // the terminal topic this one continues
	// Class is case (a thing Afi tracks) or collection (a Pinned Topic that
	// collects others: Travel, Money, or your own watch Topic).
	Class Class `json:"class"`
	// Pinned keeps a Topic: it never archives. Collections are always pinned.
	Pinned bool `json:"pinned,omitempty"`
	// Rule is a collection's membership rule; nil for a case.
	Rule *CollectRule `json:"rule,omitempty"`
	// Channel is the one collection a thread (case) lives in; "" means it
	// lives only in the home chat, which is the catch-all.
	Channel string `json:"channel,omitempty"`
	// Collections is kept for reads of the member table; a case has at most one.
	Collections []string `json:"collections,omitempty"`
	// ClosedAt is when the Topic entered a terminal state.
	ClosedAt *time.Time `json:"closedAt,omitempty"`
	// ArchivedAt is set by the archive rule; archived Topics leave the sidebar.
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	// ChatID is the Afi conversation held inside this Topic.
	ChatID string `json:"chatId,omitempty"`
	// StartedFrom is the conversation this Topic was spun off from.
	StartedFrom string `json:"startedFrom,omitempty"`
	// Origin of a collection: auto (born after the 3rd case of a kind) or
	// yours (a watch or post Automation). Empty for cases.
	Origin string `json:"origin,omitempty"`
	// SeenSeq is the last post the person has seen; LastPostSeq/LastPostAt
	// make it unread, quiet (no post for QuietAfter) or fresh.
	SeenSeq     int64      `json:"seenSeq"`
	LastPostSeq int64      `json:"lastPostSeq"`
	LastPostAt  *time.Time `json:"lastPostAt,omitempty"`
	// Muted hides the badge and never pings.
	Muted bool `json:"muted,omitempty"`
	// NeedsYou counts open Asks on the Topic (the gold count).
	NeedsYou int `json:"needsYou"`
	// ShownRev is the fact revision the person last saw; deltas are computed
	// against it so Afi never recaps.
	ShownRev  int64     `json:"shownRev"`
	FactRev   int64     `json:"factRev"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Rev       int64     `json:"rev"`
}

// CurrentFact returns the live fact in a slot.
func (t Topic) CurrentFact(slot string) (Fact, bool) {
	for _, f := range t.Facts {
		if f.Slot == slot && f.Current() {
			return f, true
		}
	}
	return Fact{}, false
}

// TopicEvent kinds: the append-only history of a Topic.
const (
	EventCreated      = "created"
	EventFactSet      = "fact_set"
	EventSuperseded   = "fact_superseded"
	EventState        = "state"
	EventAskOpened    = "ask_opened"
	EventAskAnswered  = "ask_answered"
	EventResult       = "result"
	EventResurfaced   = "resurfaced"
	EventExpired      = "expired"
	EventShown        = "shown"
	EventSignalLinked = "signal"
)

// TopicEvent is one entry in a Topic's history.
type TopicEvent struct {
	Seq     int64     `json:"seq"`
	TopicID string    `json:"topicId"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Slot    string    `json:"slot,omitempty"`
	From    string    `json:"from,omitempty"`
	To      string    `json:"to,omitempty"`
	Signal  string    `json:"signal,omitempty"`
	Note    string    `json:"note,omitempty"`
}

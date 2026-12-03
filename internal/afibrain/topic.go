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
	// Collections are the Pinned Topics this case belongs to (many-to-many).
	Collections []string `json:"collections,omitempty"`
	// ClosedAt is when the Topic entered a terminal state.
	ClosedAt *time.Time `json:"closedAt,omitempty"`
	// ArchivedAt is set by the archive rule; archived Topics leave the sidebar.
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	// ChatID is the Afi conversation held inside this Topic.
	ChatID string `json:"chatId,omitempty"`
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

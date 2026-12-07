package afibrain

// RefKind is what a Ref segment points at. Numbers and names are Refs so the
// desk can render them as chips and the lint can see them.
type RefKind string

const (
	RefMoney   RefKind = "money"
	RefTime    RefKind = "time"
	RefDate    RefKind = "date"
	RefFlight  RefKind = "flight"
	RefBooking RefKind = "booking"
	RefHandle  RefKind = "handle"
	RefOrg     RefKind = "org"
	RefDoc     RefKind = "doc"
	RefNumber  RefKind = "number"
	RefPlace   RefKind = "place"
)

// Ref is a typed value inside a line.
type Ref struct {
	Kind  RefKind `json:"kind"`
	Value string  `json:"value"`
	ID    string  `json:"id,omitempty"`
}

// Segment is plain text or a Ref; a line is a slice of segments.
type Segment struct {
	Text string `json:"text,omitempty"`
	Ref  *Ref   `json:"ref,omitempty"`
}

// T is a text segment; R is a ref segment.
func T(s string) Segment                  { return Segment{Text: s} }
func R(k RefKind, v string) Segment       { return Segment{Ref: &Ref{Kind: k, Value: v}} }
func RID(k RefKind, v, id string) Segment { return Segment{Ref: &Ref{Kind: k, Value: v, ID: id}} }

// Plain renders segments as text, for logs, tests and word counts.
func Plain(segs []Segment) string {
	out := ""
	for _, s := range segs {
		if s.Ref != nil {
			out += s.Ref.Value
		} else {
			out += s.Text
		}
	}
	return out
}

// Item kinds: what the composer may emit.
const (
	ItemNew    = "new"    // a Topic the person has not seen
	ItemDelta  = "delta"  // changed: A → B
	ItemAsk    = "ask"    // a question with a ready answer (rendered by the Ask component)
	ItemResult = "result" // something Afi did (rendered as a result chip on its cause)
	ItemFold   = "fold"   // a count line: Still open (2), Folded today (3)
)

// Item is one line Afi says. Head is the conclusion; Detail sits behind a
// disclosure. Typed rows (thread rows, the aside) are Items; the brief,
// updates and replies are prose (voice.LintProse).
type Item struct {
	TopicID string    `json:"topicId,omitempty"`
	Kind    string    `json:"kind"`
	Head    []Segment `json:"head"`
	Detail  []Segment `json:"detail,omitempty"`
	Links   []Link    `json:"links,omitempty"`
	// Delta, when Kind is delta: the slot and its from/to values.
	Slot string `json:"slot,omitempty"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// Outcome is the policy's verdict on a proposed move (restraint grid).
type Outcome string

const (
	OutcomeAct     Outcome = "act"
	OutcomeAsk     Outcome = "ask"
	OutcomeTell    Outcome = "tell"
	OutcomeSkip    Outcome = "skip"
	OutcomePing    Outcome = "ping"
	OutcomePingAsk Outcome = "ping_ask"
)

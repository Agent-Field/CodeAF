// Package kinds registers the built-in Topic kinds: their slots (what a new
// value supersedes), expiry and status line. Each kind's slots are also the
// typed body the desk renders (TopicTravel, TopicOffer, …).
package kinds

import (
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Slots per kind. The order is the order the status line and the typed body use.
var (
	TravelSlots      = []string{"status", "outbound", "return", "booking", "refund"}
	OfferSlots       = []string{"current", "offer", "then", "ends_at", "saving", "recommendation"}
	CommitmentSlots  = []string{"what", "by", "to", "due_at", "status"}
	PrepSlots        = []string{"start_at", "attendees", "last_thread", "open_items", "doc"}
	ExpenseSlots     = []string{"merchant", "amount", "date", "card", "category", "question"}
	IncidentSlots    = []string{"system", "severity", "since", "owner", "status"}
	OpportunitySlots = []string{"org", "contact", "what", "next_step", "deadline", "status"}
	GenericSlots     = []string{"status", "next"}
)

// Register adds the built-in kinds to r.
func Register(r *ab.Registry) {
	r.RegisterKind(ab.KindSpec{Name: ab.KindTravel, Title: "Trip", Slots: TravelSlots, Expiry: afterLatestValid(24 * time.Hour)})
	r.RegisterKind(ab.KindSpec{Name: ab.KindMoneyOffer, Title: "Offer", Slots: OfferSlots, Expiry: slotValidTo("ends_at")})
	r.RegisterKind(ab.KindSpec{Name: ab.KindCommitment, Title: "Commitment", Slots: CommitmentSlots})
	r.RegisterKind(ab.KindSpec{Name: ab.KindMeetingPrep, Title: "Meeting", Slots: PrepSlots, Expiry: afterLatestValid(2 * time.Hour)})
	r.RegisterKind(ab.KindSpec{Name: ab.KindExpense, Title: "Expense", Slots: ExpenseSlots, Expiry: sinceCreated(30 * 24 * time.Hour)})
	r.RegisterKind(ab.KindSpec{Name: ab.KindIncident, Title: "Incident", Slots: IncidentSlots})
	r.RegisterKind(ab.KindSpec{Name: ab.KindOpportunity, Title: "Opportunity", Slots: OpportunitySlots})
	r.RegisterKind(ab.KindSpec{Name: ab.KindGeneric, Title: "Topic", Slots: GenericSlots})
}

func init() { Register(ab.Default) }

// afterLatestValid expires a topic d after the latest ValidTo among its
// current facts (a trip's last arrival, a meeting's end).
func afterLatestValid(d time.Duration) func(ab.Topic, time.Time) *time.Time {
	return func(t ab.Topic, _ time.Time) *time.Time {
		var latest *time.Time
		for _, f := range t.Facts {
			if f.Current() && f.ValidTo != nil && (latest == nil || f.ValidTo.After(*latest)) {
				v := *f.ValidTo
				latest = &v
			}
		}
		if latest == nil {
			return t.ExpiresAt
		}
		at := latest.Add(d)
		return &at
	}
}

// slotValidTo expires a topic when one slot's fact stops being valid (an
// offer's end time).
func slotValidTo(slot string) func(ab.Topic, time.Time) *time.Time {
	return func(t ab.Topic, _ time.Time) *time.Time {
		if f, ok := t.CurrentFact(slot); ok && f.ValidTo != nil {
			v := *f.ValidTo
			return &v
		}
		return t.ExpiresAt
	}
}

func sinceCreated(d time.Duration) func(ab.Topic, time.Time) *time.Time {
	return func(t ab.Topic, _ time.Time) *time.Time {
		if t.ExpiresAt != nil {
			return t.ExpiresAt
		}
		at := t.CreatedAt.Add(d)
		return &at
	}
}

// identity is the slot whose value names one case of a kind for good: a
// trip's booking reference is on every mail about that trip, whatever the
// mail calls it.
var identity = map[ab.Kind]string{ab.KindTravel: "booking"}

// Identity is the kind's identifying slot, "" when the kind has none.
func Identity(k ab.Kind) string { return identity[k] }

// record is, per kind, the slots that make a signal of it a finished
// record once they are filled and it asks nothing of anyone: a charge with
// its amount and the card it went on has happened. A kind not listed has
// no such signal.
var record = map[ab.Kind][]string{ab.KindExpense: {"amount", "card"}}

// Record is the kind's record slots, nil when the kind has none.
func Record(k ab.Kind) []string { return record[k] }

// naming is, per kind, the slot that names the thing a record is about
// and the slot that holds its figure: a title names both.
var naming = map[ab.Kind][2]string{ab.KindExpense: {"merchant", "amount"}}

// Naming is the kind's thing and figure slots, "" when the kind has none.
func Naming(k ab.Kind) (thing, figure string) {
	n := naming[k]
	return n[0], n[1]
}

// timeSlots are the slots whose value is the time the fact stops
// mattering: an offer's end, a meeting's start, a departure.
// A value there that names an absolute time dates the fact (its ValidTo)
// when the model gave none, so the kind's expiry follows from it.
var timeSlots = map[ab.Kind][]string{
	ab.KindMoneyOffer:  {"ends_at"},
	ab.KindMeetingPrep: {"start_at"},
	ab.KindTravel:      {"outbound", "return"},
}

// TimeSlot says the kind's slot holds the time its fact stops mattering.
func TimeSlot(k ab.Kind, slot string) bool {
	for _, s := range timeSlots[k] {
		if s == slot {
			return true
		}
	}
	return false
}

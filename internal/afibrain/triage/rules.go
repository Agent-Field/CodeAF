// Package triage turns a signal into a disposed proposal: a free rules filter
// first, then one model call (the route's model, priced at its rates) with a
// JSON schema whose answer the engine checks before anything uses it
// (unknown kinds, foreign slots, unproven topic matches and unknown watches
// are cleared). The model proposes; the engine disposes.
package triage

import (
	"regexp"
	"sort"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// Header names the rules read. Sources copy the first three from the mail;
// the calendar source and the host set the rest.
const (
	HeaderListUnsubscribe  = "List-Unsubscribe"
	HeaderPrecedence       = "Precedence"
	HeaderGmailLabels      = "X-Gmail-Labels" // comma-separated label ids (CATEGORY_PROMOTIONS, …)
	HeaderAfiSelf          = "X-Afi-Self"     // set when Afi itself made the change
	HeaderOrganizer        = "Organizer"
	HeaderAttendees        = "Attendees" // comma-separated addresses
	HeaderAttendeesChanged = "X-Afi-Attendees-Changed"
)

// Rule reasons.
const (
	ReasonBulk       = "bulk"
	ReasonPromotions = "promotions"
	ReasonSocial     = "social"
	ReasonSelfEdit   = "self_edit"
	ReasonBot        = "bot"
	// ReasonKept marks mail a drop rule matched but a keep word saved
	// (travel, receipts, security).
	ReasonKept = "kept"
	// ReasonKnownSender marks bulk mail kept because you know its sender
	// (see Relationship).
	ReasonKnownSender = "known_sender"
)

// Relationship is what you have with a mail's sender domain, computed by the
// runner from the signal store before this mail (no model call).
type Relationship struct {
	// Known: the domain has mailed you outside a list (an account or billing
	// mail, a person), or you have written to it.
	Known bool
	// Paying: a receipt from the domain says you pay for its product.
	Paying bool
}

// RuleVerdict is the free filter's answer. Kind is a hint for kept mail.
type RuleVerdict struct {
	Drop   bool
	Reason string
	Kind   ab.Kind
}

// keepWords never let a rule drop a mail: travel, money and security.
var keepWords = []struct {
	word string
	kind ab.Kind
}{
	{"booking", ab.KindTravel}, {"flight", ab.KindTravel}, {"itinerary", ab.KindTravel},
	{"cancel", ""}, {"refund", ab.KindExpense}, {"receipt", ab.KindExpense}, {"invoice", ab.KindExpense},
	{"verification", ""}, {"security alert", ""}, {"password", ""},
}

var botPrefixes = []string{"noreply", "no-reply", "no_reply", "donotreply", "do-not-reply", "notifications", "notification", "mailer-daemon", "bounce"}

// Rules is the free filter that runs before any model call. It drops bulk
// and list mail, Gmail Promotions and Social, calendar echoes of your own
// edits (only when the host has stamped the attendee change as "false", see
// NoteCalendarChange) and bot chatter, but never a mail about travel, receipts, refunds,
// invoices or account security.
func Rules(sig ab.Signal) RuleVerdict { return RulesWith(sig, Relationship{}) }

// RulesWith is Rules for a sender you may know. The bulk rule drops list
// mail you never open, so bulk mail is kept for triage when the sender is
// Known, or when you are Paying for its product and the mail is an offer
// with a deadline. Promotions, Social and bot rules are unchanged.
func RulesWith(sig ab.Signal, rel Relationship) RuleVerdict {
	v := rules(sig)
	if v.Drop && v.Reason == ReasonBulk && (rel.Known || rel.Paying && DeadlineOffer(sig)) {
		return RuleVerdict{Reason: ReasonKnownSender}
	}
	return v
}

func rules(sig ab.Signal) RuleVerdict {
	switch sig.Source {
	case ab.SourceGmail:
		return mailRules(sig)
	case ab.SourceCalendar:
		if header(sig, HeaderAfiSelf) != "" {
			return RuleVerdict{Drop: true, Reason: ReasonSelfEdit}
		}
		org := strings.ToLower(header(sig, HeaderOrganizer))
		if org != "" && org == strings.ToLower(strings.TrimSpace(sig.Owner)) && header(sig, HeaderAttendeesChanged) == "false" {
			return RuleVerdict{Drop: true, Reason: ReasonSelfEdit}
		}
	}
	return RuleVerdict{}
}

func mailRules(sig ab.Signal) RuleVerdict {
	drop := ""
	labels := strings.ToUpper(header(sig, HeaderGmailLabels))
	switch {
	case IsBulk(sig):
		drop = ReasonBulk
	case strings.Contains(labels, "CATEGORY_PROMOTIONS"):
		drop = ReasonPromotions
	case strings.Contains(labels, "CATEGORY_SOCIAL"):
		drop = ReasonSocial
	case isBot(sig) && !asks(sig):
		drop = ReasonBot
	}
	if kind, ok := keepWord(sig.Subject); ok {
		return RuleVerdict{Reason: ReasonKept, Kind: kind}
	}
	// A bot that says it charged an amount sent a receipt, whatever its
	// subject says ("Your trip with Uber"): money is never dropped. Bulk
	// and list mail stay dropped; a price in an offer is not a charge.
	if drop == ReasonBot && charge.MatchString(sig.Body) {
		return RuleVerdict{Reason: ReasonKept, Kind: ab.KindExpense}
	}
	if drop == "" {
		return RuleVerdict{}
	}
	return RuleVerdict{Drop: true, Reason: drop}
}

func keepWord(subject string) (ab.Kind, bool) {
	s := strings.ToLower(subject)
	found, kind := false, ab.Kind("")
	for _, k := range keepWords {
		if strings.Contains(s, k.word) {
			if !found || kind == "" {
				kind = k.kind
			}
			found = true
		}
	}
	return kind, found
}

// deadline is an end date in an offer: "ends Tue 1 Dec", "expires Friday",
// "until 30 Nov", "last day".
var deadline = regexp.MustCompile(`(?i)\b(?:ends?|ending|expires?|expiring|until|deadline|last day)\b`)

// price is a currency amount.
var price = regexp.MustCompile(`(?:[A-Z]{0,3}\$|€|£)\s?\d`)

// DeadlineOffer reports a mail that offers a price with an end date.
func DeadlineOffer(sig ab.Signal) bool {
	text := sig.Subject + "\n" + sig.Body
	return deadline.MatchString(text) && price.MatchString(text)
}

// IsReceipt reports a mail the rules keep as money: a receipt, invoice or
// refund by its subject, or a bot's charged amount.
func IsReceipt(sig ab.Signal) bool {
	v := rules(sig)
	return !v.Drop && v.Reason == ReasonKept && v.Kind == ab.KindExpense
}

// IsBulk reports list or bulk mail by its headers.
func IsBulk(sig ab.Signal) bool {
	p := strings.ToLower(header(sig, HeaderPrecedence))
	return header(sig, HeaderListUnsubscribe) != "" || p == "bulk" || p == "list" || p == "junk"
}

// charge is a charged amount: "charged" and a currency amount.
var charge = regexp.MustCompile(`(?is)\bcharged\b.*(?:[A-Z]{0,3}\$|€|£)\s?\d|(?:[A-Z]{0,3}\$|€|£)\s?\d.*\bcharged\b`)

var links = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)

// asks reports a question mark outside links: the bot is asking something.
func asks(sig ab.Signal) bool {
	return strings.Contains(links.ReplaceAllString(sig.Subject+"\n"+sig.Body, ""), "?")
}

func isBot(sig ab.Signal) bool {
	if len(sig.Actors) == 0 {
		return false
	}
	from := strings.ToLower(sig.Actors[0])
	if i := strings.LastIndex(from, "<"); i >= 0 {
		from = strings.TrimSuffix(from[i+1:], ">")
	}
	local, _, _ := strings.Cut(strings.TrimSpace(from), "@")
	for _, p := range botPrefixes {
		if strings.HasPrefix(local, p) {
			return true
		}
	}
	return false
}

func header(sig ab.Signal, name string) string {
	if v, ok := sig.Headers[name]; ok {
		return strings.TrimSpace(v)
	}
	for k, v := range sig.Headers {
		if strings.EqualFold(k, name) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// NoteCalendarChange stamps whether a calendar signal changed who is invited,
// compared with the previous version of the same event (nil on first sight,
// where any guest besides the owner counts as a change). It returns a copy.
func NoteCalendarChange(prev *ab.Signal, sig ab.Signal) ab.Signal {
	cur := attendeeSet(header(sig, HeaderAttendees))
	changed := false
	if prev == nil {
		owner := strings.ToLower(strings.TrimSpace(sig.Owner))
		for _, a := range cur {
			if a != owner {
				changed = true
			}
		}
	} else {
		changed = strings.Join(cur, ",") != strings.Join(attendeeSet(header(*prev, HeaderAttendees)), ",")
	}
	headers := make(map[string]string, len(sig.Headers)+1)
	for k, v := range sig.Headers {
		headers[k] = v
	}
	headers[HeaderAttendeesChanged] = "false"
	if changed {
		headers[HeaderAttendeesChanged] = "true"
	}
	sig.Headers = headers
	return sig
}

func attendeeSet(list string) []string {
	var out []string
	for _, a := range strings.Split(list, ",") {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

package triage

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func TestRules(t *testing.T) {
	mail := func(from, subject, body string, headers map[string]string) ab.Signal {
		return ab.Signal{Source: ab.SourceGmail, Owner: "me@example.test", Actors: []string{from}, Subject: subject, Body: body, Headers: headers}
	}
	event := func(headers map[string]string) ab.Signal {
		return ab.Signal{Source: ab.SourceCalendar, Owner: "me@example.test", Subject: "Planning sync", Headers: headers}
	}
	cases := []struct {
		name   string
		sig    ab.Signal
		drop   bool
		reason string
		kind   ab.Kind
	}{
		{"list-unsubscribe newsletter", mail("news@shop.example", "Weekly picks", "", map[string]string{HeaderListUnsubscribe: "<mailto:u@shop.example>"}), true, ReasonBulk, ""},
		{"precedence bulk", mail("team@saas.example", "Product update", "", map[string]string{HeaderPrecedence: "bulk"}), true, ReasonBulk, ""},
		{"precedence list", mail("dev@lists.example", "Re: patch", "", map[string]string{HeaderPrecedence: "list"}), true, ReasonBulk, ""},
		{"gmail promotions", mail("deals@shop.example", "48 hours only", "", map[string]string{HeaderGmailLabels: "INBOX,CATEGORY_PROMOTIONS"}), true, ReasonPromotions, ""},
		{"gmail social", mail("notify@social.example", "You have a new follower", "", map[string]string{HeaderGmailLabels: "CATEGORY_SOCIAL"}), true, ReasonSocial, ""},
		{"bot sender, no question", mail("noreply@github.example", "Build passed", "All checks passed.", nil), true, ReasonBot, ""},
		{"bot sender with a link", mail("noreply@github.example", "Build passed", "See https://ci.example/run?id=9 for details.", nil), true, ReasonBot, ""},
		{"bot sender asks", mail("no-reply@bank.example", "Confirm your address", "Is this still your address?", nil), false, "", ""},
		{"person writes", mail("dana@client.example", "Call moved", "Can we do 2:00 instead?", nil), false, "", ""},
		{"bulk flight cancellation is kept", mail("noreply@aircanada.example", "Your flight AC342 has been cancelled", "", map[string]string{HeaderListUnsubscribe: "<x>", HeaderPrecedence: "bulk"}), false, ReasonKept, ab.KindTravel},
		{"promotions booking is kept", mail("hotel@stay.example", "Booking confirmed: 2 nights", "", map[string]string{HeaderGmailLabels: "CATEGORY_PROMOTIONS"}), false, ReasonKept, ab.KindTravel},
		{"receipt from a bot is kept", mail("noreply@store.example", "Your receipt from Store", "Total $12.00", nil), false, ReasonKept, ab.KindExpense},
		{"a bot's charge is a receipt and is kept", mail("Uber Receipts <noreply@uber.example>", "Your Sunday morning trip with Uber", "Total C$23.40. Charged to card ending 4242.", nil), false, ReasonKept, ab.KindExpense},
		{"a bulk mail's price is not a charge", mail("offers@shop.example", "Save US$129 this week", "Charged nothing until you upgrade: US$129.", map[string]string{HeaderListUnsubscribe: "<x>"}), true, ReasonBulk, ""},
		{"refund is kept", mail("noreply@air.example", "Refund processed", "", map[string]string{HeaderPrecedence: "bulk"}), false, ReasonKept, ab.KindExpense},
		{"invoice is kept", mail("billing@saas.example", "Invoice #2041", "", map[string]string{HeaderListUnsubscribe: "<x>"}), false, ReasonKept, ab.KindExpense},
		{"verification is kept", mail("noreply@id.example", "Your verification code", "", nil), false, ReasonKept, ""},
		{"calendar self echo header", event(map[string]string{HeaderAfiSelf: "1"}), true, ReasonSelfEdit, ""},
		{"own event, attendees unchanged", event(map[string]string{HeaderOrganizer: "me@example.test", HeaderAttendeesChanged: "false"}), true, ReasonSelfEdit, ""},
		{"own event, attendees changed", event(map[string]string{HeaderOrganizer: "me@example.test", HeaderAttendeesChanged: "true"}), false, "", ""},
		{"own event, change unknown", event(map[string]string{HeaderOrganizer: "me@example.test"}), false, "", ""},
		{"someone else's event", event(map[string]string{HeaderOrganizer: "boss@example.test"}), false, "", ""},
		{"chat is never filtered", ab.Signal{Source: ab.SourceWorkAFChat, Actors: []string{"noreply@x"}, Headers: map[string]string{HeaderPrecedence: "bulk"}}, false, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Rules(c.sig)
			if got.Drop != c.drop || got.Reason != c.reason || got.Kind != c.kind {
				t.Fatalf("Rules = %+v, want drop=%t reason=%q kind=%q", got, c.drop, c.reason, c.kind)
			}
		})
	}
}

func TestNoteCalendarChange(t *testing.T) {
	owner := "me@example.test"
	cur := ab.Signal{Source: ab.SourceCalendar, Owner: owner, Headers: map[string]string{HeaderAttendees: "a@x.test,me@example.test"}}
	if got := NoteCalendarChange(nil, cur); got.Headers[HeaderAttendeesChanged] != "true" {
		t.Fatalf("first sight with guests: %v", got.Headers)
	}
	if cur.Headers[HeaderAttendeesChanged] != "" {
		t.Fatal("NoteCalendarChange mutated its input")
	}
	same := ab.Signal{Headers: map[string]string{HeaderAttendees: "me@example.test,a@x.test"}}
	if got := NoteCalendarChange(&same, cur); got.Headers[HeaderAttendeesChanged] != "false" {
		t.Fatalf("same guests: %v", got.Headers)
	}
	more := ab.Signal{Headers: map[string]string{HeaderAttendees: "a@x.test"}}
	if got := NoteCalendarChange(&more, cur); got.Headers[HeaderAttendeesChanged] != "true" {
		t.Fatalf("guest added: %v", got.Headers)
	}
	alone := ab.Signal{Source: ab.SourceCalendar, Owner: owner, Headers: map[string]string{HeaderAttendees: "me@example.test"}}
	if got := NoteCalendarChange(nil, alone); got.Headers[HeaderAttendeesChanged] != "false" {
		t.Fatalf("own solo event: %v", got.Headers)
	}
}

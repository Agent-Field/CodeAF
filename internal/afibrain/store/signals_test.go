package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

func mailSignal(id, version string) ab.Signal {
	return ab.Signal{
		Source:     ab.SourceGmail,
		ExternalID: id,
		Version:    version,
		Scope:      ab.ScopePersonal,
		Owner:      "me@example.test",
		OccurredAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC),
		ThreadKey:  "thread-1",
		Actors:     []string{"desk@airline.example"},
		Subject:    "Your flight AC342 is cancelled",
		Body:       "We cancelled AC342. Rebooked on UA902.",
		Headers:    map[string]string{"Precedence": "bulk"},
		Links:      []ab.Link{{Label: "Air Canada mail", Target: "gmail:m1"}},
	}
}

func TestInsertSignalIsIdempotentOnReplay(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	first, inserted, err := s.InsertSignal(ctx, mailSignal("m1", "100"))
	if err != nil || !inserted || first.ID == "" {
		t.Fatalf("first insert: %+v inserted=%t err=%v", first, inserted, err)
	}
	replay := mailSignal("m1", "100")
	replay.Subject = "a replay that should not overwrite"
	again, inserted, err := s.InsertSignal(ctx, replay)
	if err != nil || inserted {
		t.Fatalf("replay inserted=%t err=%v", inserted, err)
	}
	if again.ID != first.ID || again.Subject != first.Subject {
		t.Fatalf("replay returned %+v, want the existing row %+v", again, first)
	}
	newer, inserted, err := s.InsertSignal(ctx, mailSignal("m1", "101"))
	if err != nil || !inserted || newer.ID == first.ID {
		t.Fatalf("a new version is a new signal: %+v inserted=%t err=%v", newer, inserted, err)
	}
	got, err := s.GetSignal(ctx, ab.ScopePersonal, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != first.Subject || got.Headers["Precedence"] != "bulk" || len(got.Actors) != 1 ||
		len(got.Links) != 1 || !got.OccurredAt.Equal(first.OccurredAt) || got.ReceivedAt.IsZero() {
		t.Fatalf("read back %+v", got)
	}
}

func TestInsertSignalRedactsAndCapsBody(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	sig := mailSignal("m2", "1")
	sig.Body = "Card 4111 1111 1111 1111 was charged. Your code is 482913. " + strings.Repeat("x", ab.MaxSignalBody)
	got, _, err := s.InsertSignal(ctx, sig)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Body, "4111") || strings.Contains(got.Body, "482913") {
		t.Fatalf("body kept secrets: %.120q", got.Body)
	}
	if len(got.Body) > ab.MaxSignalBody {
		t.Fatalf("body %d bytes, cap %d", len(got.Body), ab.MaxSignalBody)
	}
	withHeader := mailSignal("m2h", "1")
	withHeader.Headers = map[string]string{"List-Unsubscribe": "<https://shop.example/u?token=Zx9Q8w7E6r5T4y3U>"}
	h, _, err := s.InsertSignal(ctx, withHeader)
	if err != nil || strings.Contains(h.Headers["List-Unsubscribe"], "Zx9Q8w7E6r5T4y3U") || h.Headers["List-Unsubscribe"] == "" {
		t.Fatalf("header kept a token: %v %v", h.Headers, err)
	}
	read, err := s.GetSignal(ctx, ab.ScopePersonal, got.ID)
	if err != nil || read.Body != got.Body {
		t.Fatalf("stored body differs: err=%v", err)
	}
}

func TestInsertSignalRefusesMissingScopeOrIdentity(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	noScope := mailSignal("m3", "1")
	noScope.Scope = ""
	if _, _, err := s.InsertSignal(ctx, noScope); err == nil {
		t.Fatal("a signal with no scope was stored")
	}
	noID := mailSignal("", "1")
	if _, _, err := s.InsertSignal(ctx, noID); err == nil {
		t.Fatal("a signal with no external id was stored")
	}
}

func TestSignalsStayInsideTheirScope(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	mine, _, err := s.InsertSignal(ctx, mailSignal("m4", "1"))
	if err != nil {
		t.Fatal(err)
	}
	org := ab.OrgScope("acme")
	if _, err := s.GetSignal(ctx, org, mine.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("org read of a personal signal: %v", err)
	}
	if err := s.SetSignalTriage(ctx, org, mine.ID, json.RawMessage(`{"kind":"travel"}`), "top_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("org triage write on a personal signal: %v", err)
	}
	if got, err := s.SignalsByThread(ctx, org, "thread-1"); err != nil || len(got) != 0 {
		t.Fatalf("org thread read: %d rows err=%v", len(got), err)
	}
	// The same source event in another space is that space's own row, never
	// the personal one.
	other := mailSignal("m4", "1")
	other.Scope = org
	theirs, inserted, err := s.InsertSignal(ctx, other)
	if err != nil || !inserted || theirs.ID == mine.ID || theirs.Scope != org {
		t.Fatalf("cross-scope replay: %+v inserted=%t err=%v", theirs, inserted, err)
	}
}

func TestSetSignalTriageAndThread(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	a, _, _ := s.InsertSignal(ctx, mailSignal("m5", "1"))
	later := mailSignal("m6", "1")
	later.OccurredAt = later.OccurredAt.Add(time.Hour)
	b, _, _ := s.InsertSignal(ctx, later)
	elsewhere := mailSignal("m7", "1")
	elsewhere.ThreadKey = "thread-2"
	if _, _, err := s.InsertSignal(ctx, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSignalTriage(ctx, ab.ScopePersonal, a.ID, json.RawMessage(`{"kind":"travel"}`), "top_1"); err != nil {
		t.Fatal(err)
	}
	raw, topic, err := s.SignalTriage(ctx, ab.ScopePersonal, a.ID)
	if err != nil || string(raw) != `{"kind":"travel"}` || topic != "top_1" {
		t.Fatalf("triage read back %s %q %v", raw, topic, err)
	}
	if err := s.SetSignalTriage(ctx, ab.ScopePersonal, "sig_missing", json.RawMessage(`{}`), ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing signal: %v", err)
	}
	thread, err := s.SignalsByThread(ctx, ab.ScopePersonal, "thread-1")
	if err != nil || len(thread) != 2 || thread[0].ID != a.ID || thread[1].ID != b.ID {
		t.Fatalf("thread = %+v err=%v", thread, err)
	}
}

func TestIngestBatchCommitsSignalsAndCursorTogether(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	if c, err := s.Cursor(ctx, ab.SourceGmail, ab.ScopePersonal); err != nil || c != "" {
		t.Fatalf("fresh cursor %q %v", c, err)
	}
	batch := []ab.Signal{mailSignal("b1", "1"), mailSignal("b2", "1")}
	for i := range batch {
		batch[i].Scope = "" // the host stamps scope
	}
	fresh, err := s.IngestBatch(ctx, ab.ScopePersonal, ab.SourceGmail, batch, "h200")
	if err != nil || len(fresh) != 2 || fresh[0].Scope != ab.ScopePersonal {
		t.Fatalf("batch: %+v err=%v", fresh, err)
	}
	if c, _ := s.Cursor(ctx, ab.SourceGmail, ab.ScopePersonal); c != "h200" {
		t.Fatalf("cursor %q, want h200", c)
	}
	// A replayed batch inserts nothing new but still advances.
	fresh, err = s.IngestBatch(ctx, ab.ScopePersonal, ab.SourceGmail, batch, "h201")
	if err != nil || len(fresh) != 0 {
		t.Fatalf("replayed batch: %d new err=%v", len(fresh), err)
	}
	// A batch that fails part-way keeps nothing and leaves the cursor.
	bad := []ab.Signal{mailSignal("b3", "1"), mailSignal("", "1")}
	if _, err := s.IngestBatch(ctx, ab.ScopePersonal, ab.SourceGmail, bad, "h300"); err == nil {
		t.Fatal("a bad batch committed")
	}
	if c, _ := s.Cursor(ctx, ab.SourceGmail, ab.ScopePersonal); c != "h201" {
		t.Fatalf("cursor moved to %q after a failed batch", c)
	}
	if got, _ := s.SignalsByThread(ctx, ab.ScopePersonal, "thread-1"); len(got) != 2 {
		t.Fatalf("failed batch left %d signals, want 2", len(got))
	}
	// Cursors are per scope and per source.
	if c, _ := s.Cursor(ctx, ab.SourceGmail, ab.OrgScope("acme")); c != "" {
		t.Fatalf("org cursor leaked: %q", c)
	}
	if c, _ := s.Cursor(ctx, ab.SourceCalendar, ab.ScopePersonal); c != "" {
		t.Fatalf("calendar cursor leaked: %q", c)
	}
}

func TestIngestBatchRefusesAnotherScopeOrSource(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	foreign := mailSignal("c1", "1")
	foreign.Scope = ab.OrgScope("acme")
	if _, err := s.IngestBatch(ctx, ab.ScopePersonal, ab.SourceGmail, []ab.Signal{foreign}, "x"); !errors.Is(err, ab.ErrScopeWall) {
		t.Fatalf("a signal from another space joined the batch: %v", err)
	}
	padded := mailSignal("c3", "1")
	padded.Source = " gmail "
	if _, err := s.IngestBatch(ctx, ab.ScopePersonal, " gmail ", []ab.Signal{padded}, "y"); err != nil {
		t.Fatalf("padded source name: %v", err)
	}
	if c, _ := s.Cursor(ctx, ab.SourceGmail, ab.ScopePersonal); c != "y" {
		t.Fatalf("cursor stored under an untrimmed source: %q", c)
	}
	cal := mailSignal("c2", "1")
	cal.Source = ab.SourceCalendar
	if _, err := s.IngestBatch(ctx, ab.ScopePersonal, ab.SourceGmail, []ab.Signal{cal}, "x"); err == nil {
		t.Fatal("a calendar signal joined a gmail batch")
	}
	if c, _ := s.Cursor(ctx, ab.SourceGmail, ab.ScopePersonal); c != "y" {
		t.Fatalf("cursor moved to %q", c)
	}
}

func TestSetCursor(t *testing.T) {
	s, ctx := openTest(t), context.Background()
	if err := s.SetCursor(ctx, ab.SourceCalendar, ab.ScopePersonal, "sync-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCursor(ctx, ab.SourceCalendar, ab.ScopePersonal, "sync-2"); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Cursor(ctx, ab.SourceCalendar, ab.ScopePersonal); c != "sync-2" {
		t.Fatalf("cursor %q", c)
	}
	if err := s.SetCursor(ctx, ab.SourceCalendar, "", "x"); err == nil {
		t.Fatal("a cursor with no scope was stored")
	}
}

func TestRedact(t *testing.T) {
	cases := []struct{ in, gone, keep string }{
		{"Visa 4111-1111-1111-1111 ok", "4111", "Visa"},
		{"card 4111111111111111.", "4111111111111111", "card"},
		{"Your verification code is 482913", "482913", "verification code"},
		{"PIN: 12345678", "12345678", "PIN"},
		{"key sk-or-v1-abcdef0123456789abcdef0123456789", "sk-or-v1-abcdef", "key"},
		{"Authorization: Bearer abc.DEF_123-456ghiJKLmnoPQRstu", "abc.DEF_123", "Authorization"},
		{"token ghp_0123456789abcdefABCDEF0123456789abcd", "ghp_0123", "token"},
		{"https://x.example/reset?token=Zx9Q8w7E6r5T4y3U&u=1", "Zx9Q8w7E6r5T4y3U", "x.example"},
		{"jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.sflKxwRJSMeKKF2QT4fwpMeJf36", "eyJhbGci", "jwt"},
	}
	for _, c := range cases {
		got := Redact(c.in)
		if strings.Contains(got, c.gone) || !strings.Contains(got, c.keep) {
			t.Errorf("Redact(%q) = %q", c.in, got)
		}
	}
	// Things a person needs stay readable.
	for _, keep := range []string{
		"Flight UA902 departs 18:05 on 2026-12-08",
		"Refund of $1,250.00 to booking ABC123",
		"Call +1 416 555 1234",
		"Order total 12345",
	} {
		if got := Redact(keep); got != keep {
			t.Errorf("Redact(%q) = %q, want unchanged", keep, got)
		}
	}
}

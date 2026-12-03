package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
)

// shadowRig is a rig whose runner only records would-have-pinged rows.
func shadowRig(t *testing.T) *rig {
	g := newRig(t)
	g.r = New(Deps{Store: g.st, Topics: topics.New(g.st), Registry: ab.Default, Sources: []ab.Source{g.src},
		Completer: g.model, Home: g.home, Now: func() time.Time { return g.now }, Loc: toronto, Ping: WouldPing(g.st, toronto)})
	return g
}

// IN SHADOW MODE A PING IS ONLY A ROW, and the day's summary counts topics,
// what needs you, the pings that would have gone out and the invariant
// violations the store can show.
func TestShadowDailySummaryCountsWithoutContent(t *testing.T) {
	g := shadowRig(t)
	ctx := context.Background()
	for i := 1; i <= 2; i++ {
		g.model.answers["booking B"+itoa(i)+" "] = cancelJSON(i)
		g.src.push(mail("m-cancel-"+itoa(i), "Your booking B"+itoa(i)+" has been cancelled", "Refund pending.", nil, t0.Add(time.Duration(i)*time.Minute)))
	}
	if res := g.step(); res.Pings != 2 {
		t.Fatalf("step = %+v, want 2 pings taken", res)
	}
	s, err := g.r.DailySummary(ctx, ab.ScopePersonal, g.now)
	if err != nil {
		t.Fatal(err)
	}
	if s != (Summary{Day: "2026-11-23", Topics: 2, NeedsYou: 2, WouldPing: 2, Violations: 0}) {
		t.Fatalf("summary = %+v", s)
	}

	// An expired thread left open, and an Ask shown three times, are two
	// violations.
	past := g.now.Add(-time.Hour)
	if _, err := topics.New(g.st).Apply(ctx, ab.ScopePersonal, topics.Update{Key: "offer:old", Kind: ab.KindMoneyOffer, Title: "Old offer",
		Expires: &past, At: g.now.Add(-2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	asks, err := g.st.OpenAsks(ctx, ab.ScopePersonal)
	if err != nil || len(asks) == 0 {
		t.Fatalf("asks %v %v", asks, err)
	}
	for i := 0; i < 3; i++ {
		if err := g.st.RecordShown(ctx, ab.ScopePersonal, asks[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	if s, err = g.r.DailySummary(ctx, ab.ScopePersonal, g.now); err != nil || s.Violations != 2 {
		t.Fatalf("summary = %+v %v, want 2 violations", s, err)
	}
	if _, err := g.r.DailySummary(ctx, ab.Scope(""), g.now); err == nil {
		t.Fatal("an invalid scope was summarized")
	}

	// The line is counts only, in a private file.
	path := filepath.Join(t.TempDir(), "shadow.log")
	if err := AppendShadowLog(path, s); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("shadow.log %v %v", info, err)
	}
	raw, _ := os.ReadFile(path)
	if got := string(raw); got != "2026-11-23 topics=3 needs_you=2 would_ping=2 violations=2\n" {
		t.Fatalf("shadow.log = %q", got)
	}
	for _, secret := range []string{"Trip", "booking", "Rebook", "Old offer"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("shadow.log carries content %q", secret)
		}
	}
}

// A SUPERSEDED VALUE COUNTS AS SPOKEN ONLY WHOLE.
func TestContainsValueIsWholeValue(t *testing.T) {
	for _, c := range []struct {
		text, v string
		want    bool
	}{
		{"Return is AC342 at 6:05 pm.", "AC342", true},
		{"Gate 10 opens soon.", "1", false},
		{"See you Monday.", "Mon", false},
		{"Moved to Mon 30 Nov.", "Mon 30 Nov", true},
	} {
		if got := containsValue(c.text, c.v); got != c.want {
			t.Errorf("containsValue(%q, %q) = %v", c.text, c.v, got)
		}
	}
}

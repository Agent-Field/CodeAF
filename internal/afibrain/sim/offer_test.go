package sim_test

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/sim"
)

// A vendor's offer is news, not a choice. Its body states a price and when
// the offer ends and asks the person nothing; letting it run out costs
// nothing, so no decision is put to the person (AFI-ARCHITECTURE §14.5,
// §14.8: a decision is pending only on typed evidence such as the sender
// asking for one). The offer still ends: it keeps its end date and expires.
// A renewal is not an offer: it charges the person on a date unless they
// change or stop it, a deadline the sender puts to them, so it keeps its Ask.
func TestAnOfferThatAsksNothingIsNews(t *testing.T) {
	offers := map[string]bool{"offer": true, "revival": true}
	seen := map[string]int{}
	for _, p := range sim.PersonaIDs() {
		for _, o := range []sim.Options{{Persona: p, Days: sim.HorizonMonth, Seed: 3}, {Persona: p, Days: 7, Seed: 5, Perturb: []string{"revive", "contra"}}} {
			sc := gen(t, o)
			for _, s := range sc.Signals {
				tr := s.Truth
				if tr == nil || tr.Kind != ab.KindMoneyOffer {
					continue
				}
				seen[tr.Event]++
				switch {
				case offers[tr.Event] && (tr.Ask != nil || s.Label.NeedsYou || s.Label.AskNeeded || s.Triage.Question != nil):
					t.Errorf("%s %s: the offer %q asks nothing, yet the truth puts a question to the person", sc.Name(), s.ID(), s.Signal.Body)
				case offers[tr.Event] && tr.Expires == nil:
					t.Errorf("%s %s: the offer %q has no end", sc.Name(), s.ID(), s.Signal.Body)
				case tr.Event == "renewal" && tr.Ask == nil && !tr.Resolves:
					t.Errorf("%s %s: the renewal %q lost its deadline", sc.Name(), s.ID(), s.Signal.Body)
				}
			}
		}
	}
	for _, e := range []string{"offer", "revival", "renewal"} {
		if seen[e] == 0 {
			t.Errorf("no %s was generated", e)
		}
	}
}

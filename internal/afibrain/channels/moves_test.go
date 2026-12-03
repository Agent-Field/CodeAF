package channels

import (
	"testing"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// THE PERSON'S NAME WINS: a channel the person named is never proposed for
// a merge, either way, even when it overlaps completely.
func TestMergesSkipAChannelThePersonNamed(t *testing.T) {
	cs := []ChannelInfo{
		{ID: "c-money", Name: "money", Origin: ab.OriginAuto, RecentKinds: map[ab.Kind]int{ab.KindExpense: 3}, RecentActors: []string{"stripe.com"}},
		{ID: "c-bills", Name: "bills", Origin: ab.OriginAuto, NamedByYou: true, RecentKinds: map[ab.Kind]int{ab.KindExpense: 3}, RecentActors: []string{"stripe.com"}},
	}
	if got := Merges(cs); len(got) != 0 {
		t.Fatalf("Merges = %+v, want nothing: #bills was named by you", got)
	}
}

package factory

import (
	"slices"
	"strings"
	"time"
)

// ── COLLABORATION EVIDENCE BETWEEN LINKED MEMBERS ───────────────────────────
//
// Two members are seen working together only through jobs that name both of
// them by proof: a job filed from an outside account a member confirmed is
// theirs ([IdentityLink], [Item.AuthorAccount]). Over the jobs a caller may
// read (the caller's own view of the floor, never more), two such members
//
//   - share a THREAD when each authored a job from the same conversation on
//     the source ([Item.SourceThread]: one Slack thread);
//   - share a TICKET when one authored a job and the other is its person
//     ([Item.Person]).
//
// LastAt is the newest of the jobs counted. Nothing else is guessed: a job
// whose author no confirmed link names counts for nobody.

// CollaborationMaxPeople is the most people one collaboration read asks about.
const CollaborationMaxPeople = 100

// Collaboration is the evidence between two members, People in handle order.
type Collaboration struct {
	People        []string  `json:"people"`
	SharedThreads int       `json:"shared_threads"`
	SharedTickets int       `json:"shared_tickets"`
	LastAt        time.Time `json:"last_at"`
}

// Collaborations is one read: Me is the caller when only their own pairs were
// asked for.
type Collaborations struct {
	Me    string          `json:"me,omitempty"`
	Pairs []Collaboration `json:"pairs"`
}

// CollaborationAmong is the evidence between every two of people over items,
// with linked naming each confirmed "<provider>:<account>" ([Item.AuthorAccount])
// by its member's handle. A non-empty me keeps only the pairs that include me.
// Pairs with no evidence are left out.
func CollaborationAmong(items []Item, linked map[string]string, people []string, me string) []Collaboration {
	want := map[string]bool{}
	for _, p := range people {
		if h := NormalizeHandle(strings.TrimPrefix(strings.TrimSpace(p), "@")); h != "" {
			want[h] = true
		}
	}
	me = NormalizeHandle(me)
	if me != "" {
		want[me] = true
	}
	type key [2]string
	pairs := map[key]*Collaboration{}
	pair := func(a, b string, at time.Time) *Collaboration {
		if a == "" || b == "" || a == b || !want[a] || !want[b] || (me != "" && a != me && b != me) {
			return nil
		}
		if b < a {
			a, b = b, a
		}
		c := pairs[key{a, b}]
		if c == nil {
			c = &Collaboration{People: []string{a, b}}
			pairs[key{a, b}] = c
		}
		if at.After(c.LastAt) {
			c.LastAt = at
		}
		return c
	}
	threads := map[string]map[string]time.Time{}
	for _, it := range items {
		if it.AuthorAccount == "" {
			continue
		}
		author := NormalizeHandle(linked[it.AuthorAccount])
		if author == "" {
			continue
		}
		if it.SourceThread != "" {
			said := threads[it.SourceThread]
			if said == nil {
				said = map[string]time.Time{}
				threads[it.SourceThread] = said
			}
			if it.Created.After(said[author]) || said[author].IsZero() {
				said[author] = it.Created
			}
		}
		if c := pair(author, it.Person(), it.Created); c != nil {
			c.SharedTickets++
		}
	}
	for _, said := range threads {
		authors := make([]string, 0, len(said))
		for h := range said {
			authors = append(authors, h)
		}
		slices.Sort(authors)
		for i, a := range authors {
			for _, b := range authors[i+1:] {
				at := said[a]
				if said[b].After(at) {
					at = said[b]
				}
				if c := pair(a, b, at); c != nil {
					c.SharedThreads++
				}
			}
		}
	}
	out := make([]Collaboration, 0, len(pairs))
	for _, c := range pairs {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(x, y Collaboration) int {
		if c := strings.Compare(x.People[0], y.People[0]); c != 0 {
			return c
		}
		return strings.Compare(x.People[1], y.People[1])
	})
	return out
}

// Package channels is the pure decision logic for Afi's channels (option C):
// where a new thread goes, when a channel is earned, which channels overlap
// enough to merge, and which fold as quiet. No store, no I/O.
//
// Design: AFI-ARCHITECTURE.md §1 "Channels and threads (option C, final)".
package channels

import (
	"sort"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// PlaceThreshold is the lowest score at which a thread joins a channel.
// Below it the thread lives only in the home chat, the catch-all.
const PlaceThreshold = 0.5

// Placement weights: a name match, the channel's recent share of this kind,
// and the share of the thread's actors the channel has seen recently.
const (
	WeightName   = 0.6
	WeightKinds  = 0.3
	WeightActors = 0.2
)

// eps absorbs float error at the thresholds.
const eps = 1e-9

// ActionChannelCreate is the trust-ladder action type for proposing a new
// channel: Afi asks first and is trusted after enough approvals.
const ActionChannelCreate = "channel_create"

// ThreadInfo is what placement knows about a new thread.
type ThreadInfo struct {
	Kind   ab.Kind
	Title  string
	Actors []string // handles or email addresses
	// Area is triage's proposed one-word area.
	Area string
	// FromAutomation is the Automation whose run produced the thread, if any.
	FromAutomation string
}

// ChannelInfo is what placement knows about an existing channel.
type ChannelInfo struct {
	ID   string
	Name string
	// Area is the area an auto channel was earned for. Your rename changes
	// its name, never its area.
	Area         string
	Origin       string // ab.OriginAuto | ab.OriginAgent
	RecentKinds  map[ab.Kind]int
	RecentActors []string
	Muted        bool
	AgentJob     *ab.AgentJob
	// NamedByYou: the person named this channel (RenamedByYou); no automatic
	// rename or merge touches it.
	NamedByYou bool
}

// LearnedMove is policy memory: the person moved a thread of this kind, from
// this actor or sender domain, into ChannelID.
type LearnedMove struct {
	Kind      ab.Kind
	Actor     string
	Domain    string
	ChannelID string
}

// Placement is where a thread goes. ChannelID "" means the home chat only.
type Placement struct {
	ChannelID string
	Score     float64
	Reason    string
}

// Place picks the best channel for a thread, or none.
//
// Rules, in order:
//   - a thread from an agent channel's own Automation goes there (score 1);
//   - the person's latest learned move matching kind and actor or sender
//     domain wins outright (score 1);
//   - otherwise each channel scores WeightName when its name is the proposed name,
//     the thread's area or the kind's default area, plus up to WeightKinds for the
//     share of its recent threads of this kind, plus up to WeightActors for the share
//     of the thread's actors it has seen recently. The best channel wins at
//     or above PlaceThreshold; ties go to the earlier channel.
//
// Agent channels take threads only from their own runs.
func Place(t ThreadInfo, chans []ChannelInfo, moves []LearnedMove, proposed string) Placement {
	if t.FromAutomation != "" {
		for _, c := range chans {
			if isAgent(c) && c.AgentJob != nil && c.AgentJob.AutomationID == t.FromAutomation {
				return Placement{ChannelID: c.ID, Score: 1, Reason: "agent run"}
			}
		}
	}
	for i := len(moves) - 1; i >= 0; i-- {
		m := moves[i]
		if m.Kind != t.Kind || !movedFrom(m, t.Actors) {
			continue
		}
		for _, c := range chans {
			if c.ID == m.ChannelID {
				return Placement{ChannelID: c.ID, Score: 1, Reason: "learned move"}
			}
		}
	}
	names := map[string]bool{}
	for _, n := range []string{proposed, t.Area, ab.KindArea[t.Kind]} {
		if n = ab.ChannelName(n); n != "" {
			names[n] = true
		}
	}
	best := Placement{Reason: "no channel fits"}
	for _, c := range chans {
		if isAgent(c) {
			continue
		}
		score, why := 0.0, []string{}
		if names[ab.ChannelName(c.Name)] || c.Area != "" && names[ab.ChannelName(c.Area)] {
			score += WeightName
			why = append(why, "name")
		}
		if s := kindShare(c.RecentKinds, t.Kind); s > 0 {
			score += WeightKinds * s
			why = append(why, "recent kinds")
		}
		if s := actorShare(t.Actors, c.RecentActors); s > 0 {
			score += WeightActors * s
			why = append(why, "actors")
		}
		if score > best.Score {
			best = Placement{ChannelID: c.ID, Score: score, Reason: strings.Join(why, ", ")}
		}
	}
	if best.Score < PlaceThreshold-eps {
		return Placement{Score: best.Score, Reason: "below threshold: home chat only"}
	}
	return best
}

func isAgent(c ChannelInfo) bool { return c.Origin == ab.OriginAgent }

func movedFrom(m LearnedMove, actors []string) bool {
	for _, a := range actors {
		if m.Actor != "" && strings.EqualFold(m.Actor, a) {
			return true
		}
		if m.Domain != "" && strings.EqualFold(m.Domain, domain(a)) {
			return true
		}
	}
	return false
}

// domain is the sender domain of an email address, or "".
func domain(actor string) string {
	if i := strings.LastIndex(actor, "@"); i > 0 {
		return strings.ToLower(actor[i+1:])
	}
	return ""
}

func kindShare(kinds map[ab.Kind]int, k ab.Kind) float64 {
	n := total(kinds)
	if n == 0 {
		return 0
	}
	return float64(kinds[k]) / float64(n)
}

func actorShare(actors, recent []string) float64 {
	if len(actors) == 0 {
		return 0
	}
	n := 0
	for _, a := range actors {
		if containsFold(recent, a) {
			n++
		}
	}
	return float64(n) / float64(len(actors))
}

func containsFold(ss []string, s string) bool {
	for _, x := range ss {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// UnplacedThread is a thread living only in the home chat.
type UnplacedThread struct {
	ID   string
	Kind ab.Kind
	Area string
	At   time.Time
}

// Proposal is a channel Afi may propose ("Start #hiring for these 3
// threads?"). When Existing is set, no channel is made: the threads go into
// that existing channel instead.
type Proposal struct {
	Name      string
	Area      string
	ThreadIDs []string
	Existing  string
}

// Earn decides whether unplaced threads have earned a new channel.
//
// Unplaced threads from the last ChannelEarnWindow are grouped by area (the
// thread's Area, else its kind's default area). The area with at least
// ChannelEarnAfter threads and the most threads wins; ties prefer a starter
// word, then the alphabet. Declined areas never compete. The name is the
// area word itself; nothing else is invented.
//
// When that name is taken by an auto channel, the proposal carries Existing
// and the threads go there: no channel is made, so the rate limits don't
// apply. Otherwise Earn returns nil when a channel was created within
// ChannelEarnEvery, or MaxAutoChannels auto channels exist. A name taken by
// an agent channel returns nil: agent channels take only their own runs.
func Earn(unplaced []UnplacedThread, chans []ChannelInfo, lastCreatedAt *time.Time, declined []string, now time.Time) *Proposal {
	no := map[string]bool{}
	for _, d := range declined {
		no[ab.ChannelName(d)] = true
	}
	groups := map[string][]string{}
	for _, u := range unplaced {
		if u.At.After(now) || now.Sub(u.At) > ab.ChannelEarnWindow {
			continue
		}
		area := ab.ChannelName(u.Area)
		if area == "" {
			area = ab.ChannelName(ab.KindArea[u.Kind])
		}
		if area == "" || no[area] {
			continue
		}
		groups[area] = append(groups[area], u.ID)
	}
	// An area that has its channel takes its unplaced threads, however few.
	for _, a := range sortedAreas(groups) {
		for _, c := range chans {
			if !isAgent(c) && (ab.ChannelName(c.Name) == a || c.Area != "" && ab.ChannelName(c.Area) == a) {
				return &Proposal{Name: a, Area: a, ThreadIDs: groups[a], Existing: c.ID}
			}
		}
	}
	area := ""
	for a, ids := range groups {
		if len(ids) < ab.ChannelEarnAfter {
			continue
		}
		if area == "" || better(a, len(ids), area, len(groups[area])) {
			area = a
		}
	}
	if area == "" {
		return nil
	}
	p := &Proposal{Name: area, Area: area, ThreadIDs: groups[area]}
	auto := 0
	for _, c := range chans {
		if c.Origin == ab.OriginAuto {
			auto++
		}
		if ab.ChannelName(c.Name) == area {
			if isAgent(c) {
				return nil
			}
			p.Existing = c.ID
			return p
		}
	}
	if lastCreatedAt != nil && now.Sub(*lastCreatedAt) < ab.ChannelEarnEvery {
		return nil
	}
	if auto >= ab.MaxAutoChannels {
		return nil
	}
	return p
}

// sortedAreas lists the groups' areas in order, so Earn is deterministic.
func sortedAreas(groups map[string][]string) []string {
	out := make([]string, 0, len(groups))
	for a := range groups {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

// better ranks area a (n threads) over area b (m threads).
func better(a string, n int, b string, m int) bool {
	if n != m {
		return n > m
	}
	if ab.IsStarter(a) != ab.IsStarter(b) {
		return ab.IsStarter(a)
	}
	return a < b
}

// MergeProposal is "#deals into #money?".
type MergeProposal struct {
	From, Into string
	Overlap    float64
}

// MergeOverlap is the lowest overlap at which Afi proposes a merge.
const MergeOverlap = 0.6

// Merges proposes channel pairs that overlap enough to merge. Overlap is the
// mean of the recent-kind overlap (shared share of each kind) and the actor
// overlap (shared actors over all actors). Pairs at or above MergeOverlap are
// taken best first, at most one proposal per channel, never an agent channel
// and never a channel the person named.
// The channel with a starter name, else more recent threads, else the
// earlier name, is the one kept (Into).
func Merges(chans []ChannelInfo) []MergeProposal {
	var all []MergeProposal
	for i, a := range chans {
		for _, b := range chans[i+1:] {
			if isAgent(a) || isAgent(b) || a.NamedByYou || b.NamedByYou {
				continue
			}
			o := (kindOverlap(a.RecentKinds, b.RecentKinds) + jaccard(a.RecentActors, b.RecentActors)) / 2
			if o < MergeOverlap-eps {
				continue
			}
			from, into := a, b
			if keep(a, b) {
				from, into = b, a
			}
			all = append(all, MergeProposal{From: from.ID, Into: into.ID, Overlap: o})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Overlap > all[j].Overlap })
	used := map[string]bool{}
	var out []MergeProposal
	for _, m := range all {
		if used[m.From] || used[m.Into] {
			continue
		}
		used[m.From], used[m.Into] = true, true
		out = append(out, m)
	}
	return out
}

// keep reports whether a, rather than b, survives a merge.
func keep(a, b ChannelInfo) bool {
	an, bn := ab.ChannelName(a.Name), ab.ChannelName(b.Name)
	if ab.IsStarter(an) != ab.IsStarter(bn) {
		return ab.IsStarter(an)
	}
	if ta, tb := total(a.RecentKinds), total(b.RecentKinds); ta != tb {
		return ta > tb
	}
	return an <= bn
}

func total(kinds map[ab.Kind]int) int {
	n := 0
	for _, v := range kinds {
		n += v
	}
	return n
}

func kindOverlap(a, b map[ab.Kind]int) float64 {
	o := 0.0
	for k := range a {
		sa, sb := kindShare(a, k), kindShare(b, k)
		if sb < sa {
			sa = sb
		}
		o += sa
	}
	return o
}

func jaccard(a, b []string) float64 {
	set := map[string]int{}
	for _, x := range a {
		set[strings.ToLower(x)] |= 1
	}
	for _, x := range b {
		set[strings.ToLower(x)] |= 2
	}
	if len(set) == 0 {
		return 0
	}
	both := 0
	for _, v := range set {
		if v == 3 {
			both++
		}
	}
	return float64(both) / float64(len(set))
}

// ChannelRowInput is what QuietFold knows about a channel row.
type ChannelRowInput struct {
	ID         string
	LastPostAt *time.Time
	CreatedAt  time.Time
	NeedsYou   int
}

// QuietFold splits channel rows into visible ones and the "N quiet" fold. A
// channel with no post for QuietAfter (counting from its creation when it
// has never posted) folds, unless it needs you. Order is kept.
func QuietFold(chans []ChannelRowInput, now time.Time) (visible, quiet []string) {
	for _, c := range chans {
		last := c.CreatedAt
		if c.LastPostAt != nil {
			last = *c.LastPostAt
		}
		if c.NeedsYou == 0 && now.Sub(last) >= ab.QuietAfter {
			quiet = append(quiet, c.ID)
			continue
		}
		visible = append(visible, c.ID)
	}
	return visible, quiet
}

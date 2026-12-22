package session

// ONE DOOR FOR A CREW'S WORDS ON THEIR WAY TO A READER THAT CAN USE THIS
// COMPUTER (review round 6).
//
// A conversation kept off this computer ([Config.keptOffComputer]) asks the
// person before its words reach one that can use it (team_reach.go). That gate
// stands on the writer's side, and each round of review found another road
// round it on the reader's: a digest that quoted the traffic, team_status's
// packets, a roster that named a team, a line matched by a handle the person
// gave someone else. So every piece of crew text a reader that can use this
// computer is handed passes through one door, [Agent.keptWordsFor], and every
// reader-facing output goes through it: lines delivered at a boundary, the
// wake's note, the digest and team_status (traffic, members, packets), the
// role note and its roster, refusals that name a team, and a mention's digest.
//
// THE DOOR'S RULE, said once ([keptWords.say]):
//
//   - Words written by a conversation kept off this computer, judged by its
//     key, are read as [keptWordsWithheld] unless the person approved those
//     exact words on a card ([teams.Card]). An author whose key is not known
//     counts as kept, and so does one whose mark cannot be read.
//   - Such words older than the reader's place in the team (its membership's
//     JoinedAt) are not shown at all: the card that approved them named who
//     was there then.
//   - A team a kept conversation made is named [teamNamedKept], unless its
//     name was on a card; a kept member's title is left out, and its question
//     and files stay with the person in the app.
//
// A reader kept off this computer itself is handed everything as before: the
// gate is about words reaching this computer, and they do not.
//
// The one read the door does not cover is team_read of a kept member's
// conversation by a manager that can use this computer, which is an open owner
// decision.

import (
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/teams"
)

// keptWordsWithheld is what a reader that can use this computer reads in
// place of words a conversation kept off this computer wrote and the person
// did not approve for it.
const keptWordsWithheld = "[not shown: words from a conversation kept off this computer]"

// The authors that are never kept: the person's own words, and codeaf's.
const (
	keptAuthorPerson = "\x00person"
	keptAuthorCodeaf = "\x00codeaf"
)

// keptCodeafWords are the words codeaf itself writes on a member's line (an
// event's text), which are nobody's model's and are read whoever's line holds
// them.
var keptCodeafWords = map[string]bool{
	teams.StoppedByPerson:    true,
	teamAskingWithheld:       true,
	"stopped by the manager": true,
}

// keptWords is one reader's door.
type keptWords struct {
	// open says the reader can use this computer, so the door's rule holds.
	open    bool
	config  Config
	profile string
	// file is who is who, for an author found by key; nil reads each author by
	// its key alone.
	file *teams.File
	// team is the team whose traffic is read, "" for none: who may have
	// written a line the log stamped no writer on.
	reading string
	// since is the reader's place in the team being read; zero is none.
	since  time.Time
	carded func(string) bool
	kept   map[string]bool
	makers map[string]bool
}

// keptWordsFor is the door for this conversation reading crew text, with the
// teams it knows (nil for none) and its place in the team it reads (zero for
// none).
func (a *Agent) keptWordsFor(file *teams.File, since time.Time) *keptWords {
	if a.config.keptOffComputer() {
		return &keptWords{}
	}
	profile := a.config.teamProfile()
	return &keptWords{open: true, config: a.config, profile: profile, file: file, since: since,
		carded: teams.Carded(profile), kept: map[string]bool{}, makers: map[string]bool{}}
}

// at is the door for the same reader reading team, where it holds the place
// since.
func (k *keptWords) at(team string, since time.Time) *keptWords {
	if k == nil || !k.open {
		return k
	}
	other := *k
	other.reading, other.since = team, since
	return &other
}

// say is THE rule: text written by authors (conversation keys, "" for one not
// known, or [keptAuthorPerson] / [keptAuthorCodeaf]) at when (zero for not
// known), as this reader may read it.
func (k *keptWords) say(text string, when time.Time, authors ...string) string {
	if k.withheld(text, when, authors...) {
		return keptWordsWithheld
	}
	return text
}

// withheld is whether [keptWords.say] keeps text from this reader.
func (k *keptWords) withheld(text string, when time.Time, authors ...string) bool {
	if k == nil || !k.open || strings.TrimSpace(text) == "" || keptCodeafWords[strings.TrimSpace(text)] {
		return false
	}
	if !k.keptAmong(authors) {
		return false
	}
	return k.before(when) || !k.carded(text)
}

// before is whether when is older than the reader's place in the team.
func (k *keptWords) before(when time.Time) bool {
	return !k.since.IsZero() && !when.IsZero() && when.Before(k.since)
}

// keptAmong is whether any of authors is kept; none at all is not known.
func (k *keptWords) keptAmong(authors []string) bool {
	if len(authors) == 0 {
		return true
	}
	for _, author := range authors {
		if k.authorKept(author) {
			return true
		}
	}
	return false
}

// authorKept is whether the conversation key wrote words kept off this
// computer: its mark says so, cannot be read, or the key is not known.
func (k *keptWords) authorKept(key string) bool {
	switch key {
	case keptAuthorPerson, keptAuthorCodeaf:
		return false
	case "":
		return true
	}
	if kept, ok := k.kept[key]; ok {
		return kept
	}
	member, ok := keptFindMember(k.file, func(m teams.Member) bool { return m.Key == key })
	if !ok {
		member = teams.Member{Key: key, File: key}
	}
	kept := k.config.memberKept(member)
	k.kept[key] = kept
	return kept
}

// keptFindMember is the first member or former member of file that match
// takes.
func keptFindMember(file *teams.File, match func(teams.Member) bool) (teams.Member, bool) {
	if file == nil {
		return teams.Member{}, false
	}
	for _, team := range file.Teams {
		for _, m := range team.Members {
			if match(m) {
				return m, true
			}
		}
	}
	for _, team := range file.Teams {
		for _, m := range team.FormerMembers {
			if match(m) {
				return m, true
			}
		}
	}
	return teams.Member{}, false
}

// ── entries ─────────────────────────────────────────────────────────────────

// entry is e as this reader may read it, and false when it is not shown at
// all: kept words older than the reader's place.
func (k *keptWords) entry(e teams.Entry) (teams.Entry, bool) {
	if k == nil || !k.open {
		return e, true
	}
	if e.Packet != "" && (e.Kind == teams.KindPacket || teams.IsRuling(e)) {
		p, err := teams.PacketByID(k.profile, e.Packet)
		if err != nil {
			if k.before(e.At) {
				return e, false
			}
			e.Text = k.say(e.Text, e.At)
			return e, true
		}
		if !k.packetClear(p, e.At) {
			if k.keptAmong(k.packetAuthors(p)) && k.before(e.At) {
				return e, false
			}
			e.Text = keptWordsWithheld
		}
		return e, true
	}
	authors := k.entryAuthors(e)
	if strings.TrimSpace(e.Text) != "" && k.keptAmong(authors) && k.before(e.At) && !keptCodeafWords[strings.TrimSpace(e.Text)] {
		return e, false
	}
	e.Text = k.say(e.Text, e.At, authors...)
	return e, true
}

// entries is log as this reader may read it, in order.
func (k *keptWords) entries(log []teams.Entry) []teams.Entry {
	if k == nil || !k.open {
		return log
	}
	out := make([]teams.Entry, 0, len(log))
	for _, e := range log {
		if read, ok := k.entry(e); ok {
			out = append(out, read)
		}
	}
	return out
}

// entryAuthors is who wrote e's words: the person, codeaf (or the
// conversation a codeaf line quotes, [teams.Entry.WordsBy]), or the member or
// manager the log stamped when it was written. A line it stamped no writer on
// (one written before writers were, or carried from another machine) may be
// anyone's the team being read has held.
func (k *keptWords) entryAuthors(e teams.Entry) []string {
	switch e.From {
	case teams.FromYou:
		return []string{keptAuthorPerson}
	case teams.FromSystem:
		if e.WordsBy != "" {
			return []string{e.WordsBy}
		}
		return []string{keptAuthorCodeaf}
	}
	if e.FromKey == "" {
		return k.teamEveryone(k.reading)
	}
	return []string{e.FromKey}
}

// teamEveryone is every conversation team id has held: its members and
// former members, and every one [keptWords.teamWriters] names. A team not
// known, or one that held nobody, is an author not known.
func (k *keptWords) teamEveryone(id string) []string {
	file := k.teamFile(id)
	if file == nil {
		return []string{""}
	}
	t, ok := file.Team(id)
	if !ok {
		return []string{""}
	}
	var everyone []string
	for _, m := range append(append([]teams.Member(nil), t.Members...), t.FormerMembers...) {
		everyone = append(everyone, m.Key)
	}
	for _, key := range []string{t.Manager, t.FormerManager, t.Founder} {
		if key != "" {
			everyone = append(everyone, key)
		}
	}
	if len(everyone) == 0 {
		return []string{""}
	}
	return everyone
}

// teamFile is the teams file that knows team id: the reader's, else the one
// on disk, else nil.
func (k *keptWords) teamFile(id string) *teams.File {
	if k.file != nil && keptHasTeam(k.file, id) {
		return k.file
	}
	if open, err := teams.LoadOpen(k.profile); err == nil {
		return open
	}
	return k.file
}

// ── packets ─────────────────────────────────────────────────────────────────

// packetRaiser is who wrote a packet's question, options and recommendation.
func (k *keptWords) packetRaiser(p teams.Packet) []string {
	switch p.RaisedBy {
	case teams.FromSystem:
		return []string{keptAuthorCodeaf}
	case teams.Person:
		return []string{keptAuthorPerson}
	}
	if len(p.Parties) > 0 && p.Parties[0].Key != "" {
		return []string{p.Parties[0].Key}
	}
	return k.teamWriters(p.Origin)
}

// teamWriters is every conversation that may have written a manager's words
// in team id when no key was stamped on them: its manager, the one before,
// and the one it was made under. A team not known is an author not known.
func (k *keptWords) teamWriters(id string) []string {
	if id == teams.Person {
		return []string{keptAuthorPerson}
	}
	file := k.teamFile(id)
	if file == nil {
		return []string{""}
	}
	t, ok := file.Team(id)
	if !ok {
		return []string{""}
	}
	writers := []string{t.Manager}
	for _, key := range []string{t.FormerManager, t.Founder} {
		if key != "" {
			writers = append(writers, key)
		}
	}
	return writers
}

func keptHasTeam(file *teams.File, id string) bool {
	_, ok := file.Team(id)
	return ok
}

// hopAuthors is who wrote an escalation's reason: the manager the store
// stamped on it, else every one the team it left may have had.
func (k *keptWords) hopAuthors(hop teams.Hop) []string {
	switch {
	case hop.By == teams.Person:
		return []string{keptAuthorPerson}
	case hop.ByKey != "":
		return []string{hop.ByKey}
	}
	return k.teamWriters(hop.From)
}

// deciderAuthors is who wrote a decided packet's decision and reason, the
// same way.
func (k *keptWords) deciderAuthors(p teams.Packet) []string {
	switch {
	case p.DecidedBy == teams.Person:
		return []string{keptAuthorPerson}
	case p.DecidedByKey != "":
		return []string{p.DecidedByKey}
	}
	return k.teamWriters(p.Team)
}

// packetAuthors is everyone whose words packet p holds.
func (k *keptWords) packetAuthors(p teams.Packet) []string {
	authors := k.packetRaiser(p)
	for _, party := range p.Parties {
		if strings.TrimSpace(party.Context) != "" {
			authors = append(authors, party.Key)
		}
	}
	for _, hop := range p.Trail {
		authors = append(authors, k.hopAuthors(hop)...)
	}
	if p.State == teams.PacketDecided {
		authors = append(authors, k.deciderAuthors(p)...)
	}
	return authors
}

// packet is p with each of its words as this reader may read them.
func (k *keptWords) packet(p teams.Packet) teams.Packet {
	if k == nil || !k.open {
		return p
	}
	when := p.At
	raiser := k.packetRaiser(p)
	p.Question = k.say(p.Question, when, raiser...)
	p.Options = append([]teams.Option(nil), p.Options...)
	for i := range p.Options {
		p.Options[i].Label = k.say(p.Options[i].Label, when, raiser...)
		p.Options[i].Consequence = k.say(p.Options[i].Consequence, when, raiser...)
	}
	if r := p.Recommendation; r != nil {
		said := *r
		said.Reason = k.say(said.Reason, when, raiser...)
		p.Recommendation = &said
	}
	p.Parties = append([]teams.Party(nil), p.Parties...)
	for i := range p.Parties {
		p.Parties[i].Context = k.say(p.Parties[i].Context, when, p.Parties[i].Key)
	}
	p.Trail = append([]teams.Hop(nil), p.Trail...)
	for i := range p.Trail {
		p.Trail[i].Reason = k.say(p.Trail[i].Reason, when, k.hopAuthors(p.Trail[i])...)
	}
	switch {
	case p.State == teams.PacketDecided:
		decider := k.deciderAuthors(p)
		if _, ok := p.Option(p.Decision); !ok {
			p.Decision = k.say(p.Decision, when, decider...)
		}
		p.Reason = k.say(p.Reason, when, decider...)
	case len(p.Trail) > 0:
		p.Reason = k.say(p.Reason, when, k.hopAuthors(p.Trail[len(p.Trail)-1])...)
	}
	return p
}

// packetClear is whether every word of p reaches this reader as it is.
func (k *keptWords) packetClear(p teams.Packet, when time.Time) bool {
	if k == nil || !k.open {
		return true
	}
	if k.keptAmong(k.packetAuthors(p)) && k.before(when) {
		return false
	}
	said := k.packet(p)
	if said.Question != p.Question || said.Reason != p.Reason || said.Decision != p.Decision {
		return false
	}
	for i := range p.Options {
		if said.Options[i] != p.Options[i] {
			return false
		}
	}
	if p.Recommendation != nil && said.Recommendation.Reason != p.Recommendation.Reason {
		return false
	}
	for i := range p.Parties {
		if said.Parties[i].Context != p.Parties[i].Context {
			return false
		}
	}
	for i := range p.Trail {
		if said.Trail[i].Reason != p.Trail[i].Reason {
			return false
		}
	}
	return true
}

// ── teams and members ───────────────────────────────────────────────────────

// teamNamedKept is what a reader that can use this computer is told in place
// of the name of a team a conversation kept off this computer named.
const teamNamedKept = "another team"

// name is t's name as this reader may read it.
func (k *keptWords) name(t teams.Team) string {
	if k == nil || !k.open || !k.makerKept(t.CreatedBy) || k.carded(t.Name) {
		return t.Name
	}
	return teamNamedKept
}

// makerKept is whether the conversation that made a team (its
// [teams.Team.CreatedBy]) is kept off this computer. The person, and a team
// made before its maker was written down, are not. The maker is read by its
// membership when the teams hold one, and by its own mark otherwise, never
// counted kept only for being in no team.
func (k *keptWords) makerKept(maker string) bool {
	maker = strings.TrimSpace(maker)
	if maker == "" || maker == "person" {
		return false
	}
	if kept, ok := k.makers[maker]; ok {
		return kept
	}
	member, ok := keptFindMember(k.file, func(m teams.Member) bool {
		return teams.ConversationName(m.Key) == maker || teams.ConversationName(m.File) == maker
	})
	if !ok && k.file != nil {
		if open, err := teams.LoadOpen(k.profile); err == nil {
			member, ok = keptFindMember(open, func(m teams.Member) bool {
				return teams.ConversationName(m.Key) == maker || teams.ConversationName(m.File) == maker
			})
		}
	}
	var kept bool
	if ok {
		kept = k.authorKept(member.Key)
	} else {
		// THE MAKER'S OWN MARK, by its conversation id ([Config.ReachesComputer]
		// is told a member that names only that).
		kept = k.config.memberKept(teams.Member{Key: maker})
	}
	k.makers[maker] = kept
	return kept
}

// team is t as this reader may read it: its name, and each member that is
// kept off this computer without its title.
func (k *keptWords) team(t teams.Team) teams.Team {
	if k == nil || !k.open {
		return t
	}
	t.Name = k.name(t)
	t.Members = append([]teams.Member(nil), t.Members...)
	for i := range t.Members {
		if k.authorKept(t.Members[i].Key) {
			t.Members[i].Word = ""
		}
	}
	return t
}

// view is file as this reader may read it, for words composed off it: every
// team as [keptWords.team] reads it. Nothing else moves, so who is where and
// who reports to whom read as before.
func (k *keptWords) view(file *teams.File) *teams.File {
	if k == nil || !k.open || file == nil {
		return file
	}
	out := *file
	out.Teams = make([]teams.Team, len(file.Teams))
	for i, t := range file.Teams {
		out.Teams[i] = k.team(t)
	}
	return &out
}

// roles is roles with every team name in them as this reader may read it.
func (k *keptWords) roles(roles []teamRole) []teamRole {
	if k == nil || !k.open || k.file == nil {
		return roles
	}
	out := append([]teamRole(nil), roles...)
	for i := range out {
		role := &out[i]
		if t, ok := k.file.Team(role.id); ok {
			role.name = k.name(t)
		}
		if t, ok := k.file.Team(role.boss); ok && role.bossName != "" {
			role.bossName = k.name(t)
		}
		if role.reportsTo != "" {
			if home, ok := k.file.Home(role.key); ok {
				if t, ok := k.file.Team(home.Team); ok {
					role.reportsTo = k.name(t)
				}
			}
		}
	}
	return out
}

// states is each member's state as this reader may read it: a member kept
// off this computer asks the person in the app, its question and its files
// left out.
func (k *keptWords) states(team teams.Team, states map[string]teams.MemberState) {
	if k == nil || !k.open {
		return
	}
	for _, member := range team.Members {
		state, ok := states[member.Key]
		if !ok || !k.authorKept(member.Key) {
			continue
		}
		if state.Question != "" {
			state.Question = ""
			state.QuestionTo = teamQuestionWithheld
		}
		state.Files = nil
		states[member.Key] = state
	}
}

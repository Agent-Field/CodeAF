package session

// A CONVERSATION KEPT OFF THIS COMPUTER ASKS BEFORE IT REACHES ONE THAT IS NOT.
//
// A conversation kept off this computer ([Config.keptOffComputer]: the home
// Afi, an Afi conversation on a task, every agent either starts) can share a
// crew with conversations the person started themselves, which carry neither
// mark and have the whole belt. Since 2026-12-21 its words reach one of those
// only after the person says yes on a card, each time: a crew verb that hands
// such a conversation words or work (team_send, team_post, team_decide,
// team_escalate, team_raise) asks first, and so does team_read of one, whose
// conversation holds what it found on this computer. A conversation that
// carries a mark, a member it started itself among them, is free to message.
//
// THE CARD IS THE APPROVAL GATE'S OWN ([Agent.askConsent]): one permission
// question on the call's row, carrying the delivery whole ([CrewReach]) so a
// surface shows who it reaches, in which crew, and the exact words. Nothing is
// remembered. The card offers no `always`, a widening answer from any surface
// is read as this once, and neither the memo nor the guardian is asked.
//
// WHAT WAS ASKED ABOUT IS WHAT IS DELIVERED. After a yes the audience is read
// again, and a conversation that can reach this computer and was not on the
// card (one that joined while the person decided, or took a handle the words
// were addressed to) stops the delivery: nothing is sent, and the model is told
// to send again, which asks again.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/teams"
)

// CrewReach is what one crew verb would hand conversations that can reach
// this computer, from one kept off it ([Question.Crew]).
type CrewReach struct {
	// Kind is what it hands them: note, directive, post, answer, escalation,
	// conflict, or read for team_read, which hands nothing and reads.
	Kind string `json:"kind"`
	// To is each conversation it reaches that can reach this computer.
	To []CrewReachTo `json:"to"`
	// Text is the exact words, whole; "" for a read.
	Text string `json:"text,omitempty"`
}

// CrewReachTo is one conversation a [CrewReach] reaches.
type CrewReachTo struct {
	// Handle is its handle with no @, "" before it has one.
	Handle string `json:"handle,omitempty"`
	// Crew is the crew it manages, else the one it is a member of, by name.
	Crew string `json:"crew,omitempty"`
}

// The kinds of [CrewReach]. A note and a directive are team_send's own words
// ([teams.KindNote], [teams.KindDirective]).
const (
	crewReachPost       = "post"
	crewReachAnswer     = "answer"
	crewReachEscalation = "escalation"
	crewReachConflict   = "conflict"
	crewReachRead       = "read"
)

// reachAsk is one crew verb's delivery as the gate sees it.
type reachAsk struct {
	// tool and args are the verb's own call, for the card's row.
	tool string
	args json.RawMessage
	// kind and text are [CrewReach.Kind] and [CrewReach.Text].
	kind, text string
	// words are the pieces of text that are delivered on their own (a
	// packet's question, each option, each side's context), each shown whole
	// in text: a yes approves each of them, as it approves text
	// ([teams.Card]).
	words []string
	// fresh, when set, is asked after a yes whether what the card showed is
	// still what will be delivered; a refusal it answers stops the delivery.
	fresh func() string
	// audience is who on this computer the delivery reaches, read when it is
	// asked: once before the card, and again after a yes.
	audience func() ([]teams.Member, error)
}

// askBeforeReach is the gate. It answers "" when this conversation is not kept
// off this computer, when nobody the delivery reaches can reach this computer,
// or when the person said yes and the delivery still reaches only who the card
// named; otherwise the refusal to hand the model, with nothing delivered.
func (a *Agent) askBeforeReach(ctx context.Context, r reachAsk) string {
	if !a.config.keptOffComputer() {
		return ""
	}
	audience, err := r.audience()
	if err != nil {
		return reachUnread(r.kind, err)
	}
	reaching := a.reaching(audience)
	if len(reaching) == 0 {
		return ""
	}
	reach := CrewReach{Kind: r.kind, Text: r.text, To: a.reachTo(reaching)}
	if refusal := a.askReach(ctx, r.tool, r.args, reach); refusal != "" {
		return refusal
	}
	audience, err = r.audience()
	if err != nil {
		return reachUnread(r.kind, err)
	}
	asked := make(map[string]bool, len(reaching))
	for _, member := range reaching {
		asked[member.Key] = true
	}
	var joined []teams.Member
	for _, member := range a.reaching(audience) {
		if !asked[member.Key] {
			joined = append(joined, member)
		}
	}
	if len(joined) > 0 {
		return reachChanged(r.kind, a.reachTo(joined))
	}
	if r.fresh != nil {
		if refusal := r.fresh(); refusal != "" {
			return refusal
		}
	}
	// WHAT THE PERSON APPROVED IS WRITTEN DOWN, so a reader that can use this
	// computer reads these words where they turn up (team_keptwords.go). A
	// record that cannot be written leaves them shown as kept words there.
	_ = teams.Card(a.config.teamProfile(), append([]string{r.text}, r.words...)...)
	return ""
}

// teamAudience is who on this computer reads entry in team id, read afresh:
// the team as this conversation's view holds it, as its manager sees it when
// managed ([managedView]).
func (a *Agent) teamAudience(ctx context.Context, id string, entry teams.Entry, managed bool) ([]teams.Member, error) {
	file, err := a.freshTeamView()
	if err != nil {
		return nil, err
	}
	team, ok := file.Team(id)
	if !ok {
		return nil, errors.New("the team is gone")
	}
	if managed {
		team = managedView(file, team)
	}
	local, _ := a.teamDeliveryTargets(ctx, teamSendTargets(team, entry))
	return local, nil
}

// freshTeamView is the teams this conversation is in, read now.
func (a *Agent) freshTeamView() (*teams.File, error) {
	a.team.mu.Lock()
	keys := append([]string(nil), a.teamKeysLocked()...)
	a.team.mu.Unlock()
	return teamView(a.config.teamProfile(), keys)
}

// bossManager is the manager of team id on this computer, read afresh: who a
// line posted up to that team reaches.
func (a *Agent) bossManager(ctx context.Context, id string) ([]teams.Member, error) {
	file, err := teams.LoadOpen(a.config.teamProfile())
	if err != nil {
		return nil, err
	}
	boss, ok := file.Team(id)
	if !ok {
		return nil, errors.New("the team above is gone")
	}
	manager, ok := boss.Member(boss.Manager)
	if !ok {
		return nil, nil
	}
	return a.localMembers(ctx, []teams.Member{manager}), nil
}

// localMembers is the members of targets this computer delivers to.
func (a *Agent) localMembers(ctx context.Context, targets []teams.Member) []teams.Member {
	local, _ := a.teamDeliveryTargets(ctx, targets)
	return local
}

// reaching is the members of targets whose conversations can reach this
// computer, each once. This conversation itself is never among them.
func (a *Agent) reaching(targets []teams.Member) []teams.Member {
	if len(targets) == 0 {
		return nil
	}
	a.team.mu.Lock()
	own := append([]string(nil), a.teamKeysLocked()...)
	a.team.mu.Unlock()
	seen := map[string]bool{}
	var out []teams.Member
	for _, member := range targets {
		if member.Key == "" || seen[member.Key] || teamHoldsKey(own, member.Key) {
			continue
		}
		seen[member.Key] = true
		if a.config.reachesComputer(member) {
			out = append(out, member)
		}
	}
	return out
}

// reachesComputer is [Config.ReachesComputer] read cautiously: no hook and a
// mark that could not be read are both a conversation that can reach this
// computer.
func (c Config) reachesComputer(member teams.Member) bool {
	if c.ReachesComputer == nil {
		return true
	}
	reaches, err := c.ReachesComputer(member)
	return reaches || err != nil
}

// memberKept is [Config.ReachesComputer] read cautiously the other way, for
// words a member's conversation wrote reaching this one: no hook and a mark
// that cannot be read are both a member kept off this computer, so its words
// are held back.
func (c Config) memberKept(member teams.Member) bool {
	if c.ReachesComputer == nil {
		return true
	}
	reaches, err := c.ReachesComputer(member)
	return !reaches || err != nil
}

// A KEPT MEMBER'S QUESTION IS THE PERSON'S, AND ITS WORDS STAY THERE. Its
// waiting event already says only that it waits ([teamAskingWithheld]); the
// digest and team_status read the question off its journal too, so a manager
// that can use this computer is told it asks the person in the app, without
// the words. A manager kept off this computer too reads them as before.

// teamQuestionWithheld is what a digest says in place of a kept member's
// question to a manager that can use this computer ([keptWords.states]).
const teamQuestionWithheld = "the person in the app"

// reachTo is members as the card names them: each handle with its crew.
func (a *Agent) reachTo(members []teams.Member) []CrewReachTo {
	file, _ := teams.LoadOpen(a.config.teamProfile())
	out := make([]CrewReachTo, 0, len(members))
	for _, member := range members {
		out = append(out, CrewReachTo{Handle: member.Handle, Crew: reachCrew(file, member.Key)})
	}
	return out
}

// reachCrew is the crew a conversation is named in: the open crew it manages,
// else the first open crew it is a member of. The root, which holds every top
// crew's manager, is nobody's crew.
func reachCrew(file *teams.File, key string) string {
	if file == nil {
		return ""
	}
	member := ""
	for _, team := range file.Teams {
		if team.Root || team.Closed() {
			continue
		}
		if team.Manager == key {
			return team.Name
		}
		if _, ok := team.Member(key); ok && member == "" {
			member = team.Name
		}
	}
	return member
}

// askReach puts reach to the person on the call's row and waits. It answers ""
// for a yes and the refusal to hand the model otherwise.
func (a *Agent) askReach(ctx context.Context, tool string, args json.RawMessage, reach CrewReach) string {
	a.mu.Lock()
	hub := a.hub
	a.mu.Unlock()
	// The two rooms with nobody in them the gate refuses in (consent.go): a
	// task node, and a conversation nobody is watching.
	if a.config.InTask || !a.config.AskConsent || hub == nil {
		a.markRefused()
		return reachNobody(reach)
	}
	call := ai.ToolCall{ID: callIDFrom(ctx), Type: "function", Function: ai.ToolCallFunction{Name: tool, Arguments: string(args)}}
	answer, err := a.askConsent(ctx, hub, call, reachReason(reach), func(id uint64) Question {
		return reachQuestion(id, call, reach)
	}, nil)
	switch {
	case err != nil:
		a.markRefused()
		return reachNotAnswered(reach, err)
	case answer.dismissed:
		a.markRefused()
		return consentDismissed
	case !answer.allow:
		a.markRefused()
		return reachRefused(reach)
	}
	return ""
}

// reachQuestion is the card: a permission question on the call's row with the
// delivery whole on it. It is no step's neighbour (no batch), so its words are
// never folded into a list of actions, and nothing on it outlives the answer.
func reachQuestion(id uint64, call ai.ToolCall, reach CrewReach) Question {
	return Question{
		ID:       id,
		Kind:     QuestionConsent,
		Ask:      AskPermission,
		Form:     FormCard,
		Asker:    Asker{Kind: AskerEngine},
		Head:     reachHead(reach),
		Reason:   reachReason(reach),
		Subject:  SubjectRef{Kind: SubjectCall, CallID: call.ID, Name: call.Function.Name},
		Options:  []AnswerOption{{Key: "1", Label: "approve"}, {Key: "3", Label: "deny", Safe: true}},
		Stakes:   StakesCostly,
		Blocking: Blocking{Turn: true},
		Scope:    []AnswerScope{ScopeOnce},
		Crew:     &reach,
	}
}

// reachHead is the card's one line: what it does, to whom, in which crew.
func reachHead(reach CrewReach) string {
	if reach.Kind == crewReachRead {
		return "Read " + reachReadWho(reach) + "?"
	}
	return "Send this to " + reachWho(reach.To) + "?"
}

// reachReason is why the card asks.
func reachReason(reach CrewReach) string {
	if reach.Kind == crewReachRead {
		return "It can use this computer, so its conversation can hold what it found there, and this conversation can't reach it. Approve reads it this once."
	}
	they := "It"
	if len(reach.To) > 1 {
		they = "They"
	}
	return they + " can use this computer, and this conversation can't. Approve sends these words this once."
}

// reachRefused is what the model is told after the person's no.
func reachRefused(reach CrewReach) string {
	if reach.Kind == crewReachRead {
		return "Not read: the person said no to reading " + reachReadWho(reach) + ". Carry on without it."
	}
	return "Not sent: the person said no to sending this to " + reachWho(reach.To) +
		". Nothing reached it. Don't send it another way; carry on without it, or tell the person what you still need."
}

// reachNobody is what the model is told when there is nobody to ask.
func reachNobody(reach CrewReach) string {
	if reach.Kind == crewReachRead {
		return "Not read: " + reachReadWho(reach) + " can use this computer, and only the person may let this conversation read it. Nobody is here to ask."
	}
	return "Not sent: " + reachWho(reach.To) + " can use this computer, and only the person may let this conversation's words reach it. Nobody is here to ask, so nothing was sent."
}

// reachNotAnswered is what the model is told when the wait ended with no
// answer. It is not the person's no, and it does not say it was.
func reachNotAnswered(reach CrewReach, err error) string {
	why := "the turn ended before the person answered"
	if errors.Is(err, context.DeadlineExceeded) {
		why = "the question timed out"
	}
	if reach.Kind == crewReachRead {
		return "Not read: " + why + ", so " + reachReadWho(reach) + " was not read."
	}
	return "Not sent: " + why + ", so nothing reached " + reachWho(reach.To) + "."
}

// reachChanged is what the model is told when the delivery would reach a
// conversation that can reach this computer and was not on the card.
func reachChanged(kind string, joined []CrewReachTo) string {
	what := "sent"
	if kind == crewReachRead {
		what = "read"
	}
	return "Not " + what + ": who this reaches changed while the person decided, and " + reachWho(joined) +
		" can use this computer and was not on the card. Try again to ask again."
}

// reachUnread is what the model is told when who the delivery reaches could
// not be read.
func reachUnread(kind string, err error) string {
	what := "sent"
	if kind == crewReachRead {
		what = "read"
	}
	return "Not " + what + ": who this reaches could not be read (" + strings.TrimSpace(err.Error()) + "), and only the person may let this conversation reach one that can use this computer."
}

// reachReadWho is a read's one conversation, "@web's conversation in harbor".
func reachReadWho(reach CrewReach) string {
	if len(reach.To) != 1 {
		return reachWho(reach.To) + "'s conversations"
	}
	to := reach.To[0]
	who := reachName(to) + "'s conversation"
	if to.Crew != "" {
		who += " in " + to.Crew
	}
	return who
}

// reachWho names conversations in prose, each crew once: "@web and @parser in
// harbor", "@release in Release prep and @docs in Docs".
func reachWho(to []CrewReachTo) string {
	var crews []string
	names := map[string][]string{}
	for _, one := range to {
		if _, seen := names[one.Crew]; !seen {
			crews = append(crews, one.Crew)
		}
		names[one.Crew] = append(names[one.Crew], reachName(one))
	}
	parts := make([]string, 0, len(crews))
	for _, crew := range crews {
		who := joinReach(names[crew])
		if crew != "" {
			who += " in " + crew
		}
		parts = append(parts, who)
	}
	return joinReach(parts)
}

// reachName is one conversation as the card names it.
func reachName(to CrewReachTo) string {
	if to.Handle == "" {
		return "a conversation"
	}
	return "@" + to.Handle
}

// packetAudience is who on this computer a word about packet p reaches, read
// afresh: its asker, or a conflict's parties, and the manager of team up when
// the packet is sent up there ("" or the person for none).
func (a *Agent) packetAudience(ctx context.Context, p teams.Packet, up string) ([]teams.Member, error) {
	file, err := teams.LoadOpen(a.config.teamProfile())
	if err != nil {
		return nil, err
	}
	targets := teamPacketRecipients(file, p)
	if up != "" && up != teams.Person {
		if at, ok := file.Team(up); ok {
			if manager, ok := at.Member(at.Manager); ok {
				targets = append(targets, manager)
			}
		}
	}
	return a.localMembers(ctx, targets), nil
}

// raiseAudience is who on this computer a conflict reaches when it is raised,
// read afresh: the manager of the lowest team above every party, who decides
// it, and the other parties, who are told it was raised.
func (a *Agent) raiseAudience(ctx context.Context, others []teams.Party, keys []string) ([]teams.Member, error) {
	file, err := teams.LoadOpen(a.config.teamProfile())
	if err != nil {
		return nil, err
	}
	var targets []teams.Member
	if at, ok := file.LCA(keys...); ok {
		if manager, ok := at.Member(at.Manager); ok {
			targets = append(targets, manager)
		}
	}
	if len(others) > 0 {
		targets = append(targets, teamPacketRecipients(file, teams.Packet{Parties: others})...)
	}
	return a.localMembers(ctx, targets), nil
}

// decidedWords is a decision as its asker is handed it: the answer in its
// option's words, then the reason.
func decidedWords(p teams.Packet, answer, reason string) string {
	words := answer
	if option, ok := p.Option(answer); ok {
		words = option.Label
	}
	if reason != "" {
		words += "\n\n" + reason
	}
	return words
}

// raisedWords is a conflict as its decider is handed it: the question, the
// raiser's side, and each option with what happens if it is chosen.
func raisedWords(question, context string, options []teams.Option) string {
	var b strings.Builder
	b.WriteString(question)
	if context != "" {
		b.WriteString("\n\n" + context)
	}
	if len(options) > 0 {
		b.WriteString("\n")
	}
	for _, option := range options {
		b.WriteString("\n" + option.ID + ". " + option.Label + ": " + option.Consequence)
	}
	return b.String()
}

// crewReachRole is what a conversation kept off this computer is told beside
// its part in a crew: what waits for the person's yes, and what a no means.
const crewReachRole = "You are kept off this computer, and a conversation the person started themselves can use it. " +
	"Your words reach one of those only after the person approves them on a card, each time: a message or a post, an answer, a question you send up, a conflict you raise, and a read of its conversation. " +
	"Members you start yourself carry your mark and need no approval. A no means nothing reached it: don't send it another way. " +
	"You add to a crew only a saved conversation kept off this computer; one that can use it joins only when the person adds it in the app."

// askPersonInstead says a question this conversation would send up to the
// manager of team id goes to the person instead: this conversation is kept
// off this computer and that manager is not, and a question handed up is
// words reaching it. The person is who such a question went to before teams,
// so nothing waits on a card: the question itself is asked of them.
func (a *Agent) askPersonInstead(file *teams.File, id string) bool {
	if !a.config.keptOffComputer() || file == nil {
		return false
	}
	team, ok := file.Team(id)
	if !ok {
		return false
	}
	manager, ok := team.Member(team.Manager)
	return ok && len(a.reaching([]teams.Member{manager})) > 0
}

package brain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/channels"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Policy memory the facade writes (procedural memory, store.RecordPolicy).
const (
	// ActionChannelRename records that the person named a channel; a later
	// auto-name must not overwrite it (RenamedByYou).
	ActionChannelRename = channels.ActionChannelRename
	// ActionThreadMove records that the person moved a thread of a kind,
	// from an actor, into a channel (LearnedMoves feeds channels.Place).
	ActionThreadMove = channels.ActionThreadMove
)

// allSeen marks every post seen (MarkSeen caps it at the last post).
const allSeen = math.MaxInt64

// ChannelAct is afi.channel.act. Every act takes the channel's expected
// revision; a stale one is refused with store.ErrStale.
//   - rename: one lowercase word, unique in scope; the person's name wins
//     and is recorded as an explicit policy;
//   - mute / unmute;
//   - seen: the channel and its threads up to Seq (0 is everything);
//   - archive: the channel leaves the list for "Archived · N".
func (b *Brain) ChannelAct(ctx context.Context, scope ab.Scope, p wire.ChannelActParams) (wire.ChannelRow, error) {
	c, err := b.channel(ctx, scope, p.ID)
	if err != nil {
		return wire.ChannelRow{}, err
	}
	if c.Rev != p.Rev {
		return wire.ChannelRow{}, store.ErrStale
	}
	switch p.Act {
	case "rename":
		err = b.renameChannel(ctx, scope, c, p.Name)
	case "mute", "unmute":
		_, err = b.st.SetMuted(ctx, scope, c.ID, c.Rev, p.Act == "mute")
	case "seen":
		err = b.channelSeen(ctx, scope, c, p.Seq)
	case "archive":
		_, err = b.st.ArchiveChannel(ctx, scope, c.ID, c.Rev)
	default:
		err = fmt.Errorf("afibrain: unknown channel act %q", p.Act)
	}
	if err != nil {
		return wire.ChannelRow{}, err
	}
	return b.channelRowByID(ctx, scope, c.ID)
}

func (b *Brain) renameChannel(ctx context.Context, scope ab.Scope, c ab.Topic, raw string) error {
	name := ab.ChannelName(raw)
	if name == "" {
		return fmt.Errorf("afibrain: a channel name is one lowercase word, not %q", raw)
	}
	if name != c.Title {
		all, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCollection, IncludeArchived: true})
		if err != nil {
			return err
		}
		var taken []string
		for _, o := range all {
			if o.ID != c.ID {
				taken = append(taken, o.Title)
			}
		}
		if ab.UniqueChannelName(name, taken) == "" {
			return store.ErrChannelNameTaken
		}
		if _, err := b.st.UpdateTopic(ctx, scope, c.ID, c.Rev, func(t *ab.Topic) error {
			t.Title = name
			return nil
		}); err != nil {
			return err
		}
	}
	_, err := b.st.RecordPolicy(ctx, scope, channels.RenamePolicy(c.ID))
	return err
}

// RenamedByYou reports whether the person named this channel, so an
// automatic rename must leave it alone.
func RenamedByYou(ctx context.Context, st *store.Store, scope ab.Scope, channelID string) (bool, error) {
	named, err := channels.RenamedByYou(ctx, st, scope)
	return named[channelID], err
}

func (b *Brain) channelSeen(ctx context.Context, scope ab.Scope, c ab.Topic, seq int64) error {
	if seq <= 0 {
		seq = allSeen
	}
	if err := b.st.MarkSeen(ctx, scope, c.ID, seq); err != nil {
		return err
	}
	ts, err := b.st.ListTopics(ctx, scope, store.ListFilter{Class: ab.ClassCase, CollectionID: c.ID})
	if err != nil {
		return err
	}
	for _, t := range ts { // post seqs are global, so one seq covers every thread
		if err := b.st.MarkSeen(ctx, scope, t.ID, seq); err != nil {
			return err
		}
	}
	return nil
}

// ChannelDraft is afi.channel.draft. AgentJobs owns the quote: it prices
// the draft before any model spend, and the quote passes through.
func (b *Brain) ChannelDraft(ctx context.Context, scope ab.Scope, sentence string) (wire.Draft, error) {
	if err := checkScope(scope); err != nil {
		return wire.Draft{}, err
	}
	agents := b.agentJobs()
	if agents == nil {
		return wire.Draft{}, ErrNoAgents
	}
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return wire.Draft{}, errors.New("afibrain: say what the channel should do")
	}
	return agents.Draft(ctx, scope, sentence)
}

// ChannelCreate is afi.channel.create: the agent channel and its Automation.
func (b *Brain) ChannelCreate(ctx context.Context, scope ab.Scope, d wire.Draft) (wire.ChannelRow, string, error) {
	if err := checkScope(scope); err != nil {
		return wire.ChannelRow{}, "", err
	}
	agents := b.agentJobs()
	if agents == nil {
		return wire.ChannelRow{}, "", ErrNoAgents
	}
	id, automationID, err := agents.Create(ctx, scope, d)
	if err != nil {
		return wire.ChannelRow{}, "", err
	}
	row, err := b.channelRowByID(ctx, scope, id)
	return row, automationID, err
}

// ChannelSteer is afi.channel.steer: the message updates the Automation, and
// AgentJobs.Steer posts the change line in the channel.
func (b *Brain) ChannelSteer(ctx context.Context, scope ab.Scope, id, text string) (wire.ChannelRow, string, error) {
	if err := checkScope(scope); err != nil {
		return wire.ChannelRow{}, "", err
	}
	agents := b.agentJobs()
	if agents == nil {
		return wire.ChannelRow{}, "", ErrNoAgents
	}
	c, err := b.channel(ctx, scope, id)
	if err != nil {
		return wire.ChannelRow{}, "", err
	}
	change, err := agents.Steer(ctx, scope, c.ID, strings.TrimSpace(text))
	if err != nil {
		return wire.ChannelRow{}, "", err
	}
	// AgentJobs.Steer posts the change line in the channel itself.
	change = updateLine(change)
	row, err := b.channelRowByID(ctx, scope, c.ID)
	return row, change, err
}

// ChannelApprove is afi.channel.approve: the person's answer to a steer
// that waited for them. AgentJobs applies a yes over the Automation's
// revision and posts the change itself; a no posts nothing.
func (b *Brain) ChannelApprove(ctx context.Context, scope ab.Scope, p wire.ChannelApproveParams) (wire.ChannelRow, string, error) {
	if err := checkScope(scope); err != nil {
		return wire.ChannelRow{}, "", err
	}
	agents := b.agentJobs()
	if agents == nil {
		return wire.ChannelRow{}, "", ErrNoAgents
	}
	c, err := b.channel(ctx, scope, p.ID)
	if err != nil {
		return wire.ChannelRow{}, "", err
	}
	change, err := agents.Approve(ctx, scope, c.ID, strings.TrimSpace(p.PendingID), p.Approve)
	if err != nil {
		return wire.ChannelRow{}, "", err
	}
	row, err := b.channelRowByID(ctx, scope, c.ID)
	return row, change, err
}

// updateLine keeps a steer change line an Update (voice.LintProse): at most
// voice.MaxUpdateSentences sentences.
func updateLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(voice.LintProse(text, voice.Update, voice.ProseContext{})) == 0 {
		return text
	}
	var out []string
	for _, m := range sentenceRe.FindAllString(text, -1) {
		if len(out) == voice.MaxUpdateSentences {
			break
		}
		out = append(out, strings.TrimSpace(m))
	}
	return strings.Join(out, " ")
}

// sentenceRe is one sentence: up to an end mark followed by space or the end.
var sentenceRe = regexp.MustCompile(`.+?(?:[.!?]+(?:\s+|$)|$)`)

// ThreadAct is afi.thread.act. Every act takes the thread's expected
// revision. Resolve and dismiss go through the state machine; move takes a
// channel id, or "" for the home chat only, and is learned.
func (b *Brain) ThreadAct(ctx context.Context, scope ab.Scope, p wire.ThreadActParams) (wire.ThreadRow, error) {
	t, err := b.thread(ctx, scope, p.ID)
	if err != nil {
		return wire.ThreadRow{}, err
	}
	if t.Rev != p.Rev {
		return wire.ThreadRow{}, store.ErrStale
	}
	switch p.Act {
	case "resolve", "dismiss":
		to := ab.StateResolved
		if p.Act == "dismiss" {
			to = ab.StateDismissed
		}
		_, err = b.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
			x.State = to
			return nil
		})
		if err == nil && p.Act == "dismiss" {
			err = b.learnDismissal(ctx, scope, t)
		}
	case "move":
		err = b.moveThread(ctx, scope, t, strings.TrimSpace(p.Channel))
	case "seen":
		seq := p.Seq
		if seq <= 0 {
			seq = allSeen
		}
		err = b.st.MarkSeen(ctx, scope, t.ID, seq)
	case "mute", "unmute":
		_, err = b.st.SetMuted(ctx, scope, t.ID, t.Rev, p.Act == "mute")
	default:
		err = fmt.Errorf("afibrain: unknown thread act %q", p.Act)
	}
	if err != nil {
		return wire.ThreadRow{}, err
	}
	return b.threadRow(ctx, scope, t.ID)
}

// learnDismissal records the dismissal as procedural memory for the
// thread's kind and first sender (memory.DismissPolicy); enough of them
// quiet the next such thread (memory.Quiet).
func (b *Brain) learnDismissal(ctx context.Context, scope ab.Scope, t ab.Topic) error {
	actors, err := b.st.ThreadActors(ctx, scope, t.ID)
	if err != nil || len(actors) == 0 {
		return err
	}
	_, err = b.st.RecordPolicy(ctx, scope, memory.DismissPolicy(t.Kind, actors[0]))
	return err
}

// moveThread places the thread by the person's hand and records the move
// as policy for its kind and first actor, the shape channels.Place reads.
func (b *Brain) moveThread(ctx context.Context, scope ab.Scope, t ab.Topic, target string) error {
	recorded := ""
	if target == "" {
		if t.Channel != "" {
			if err := b.st.RemoveMember(ctx, scope, t.Channel, t.ID); err != nil {
				return err
			}
		}
	} else {
		c, err := b.channel(ctx, scope, target)
		if err != nil {
			return err
		}
		if err := b.st.AddMember(ctx, scope, c.ID, t.ID, ab.MemberByYou); err != nil {
			return err
		}
		recorded = c.ID
	}
	actors, err := b.st.ThreadActors(ctx, scope, t.ID)
	if err != nil {
		return err
	}
	actor := ""
	if len(actors) > 0 {
		actor = actors[0]
	}
	_, err = b.st.RecordPolicy(ctx, scope, channels.MovePolicy(t.Kind, actor, recorded))
	return err
}

// LearnedMoves reads the person's thread moves back as channels.LearnedMove,
// oldest first (Place lets the latest win). Only the latest move per kind
// and actor counts, and a move back to the home chat cancels the earlier
// ones, so it is left out.
func LearnedMoves(ctx context.Context, st *store.Store, scope ab.Scope) ([]channels.LearnedMove, error) {
	return channels.LearnedMoves(ctx, st, scope)
}

var yesWords = map[string]bool{"yes": true, "y": true, "yeah": true, "yep": true, "ok": true, "okay": true,
	"approve": true, "approved": true, "sure": true, "confirm": true, "always": true}

var noWords = map[string]bool{"no": true, "n": true, "nope": true, "never": true, "stop": true,
	"skip": true, "dismiss": true, "decline": true, "cancel": true}

// negations turn any answer into a no: "do not book it" is never a yes.
var negations = map[string]bool{"no": true, "not": true, "don't": true, "dont": true, "never": true, "nope": true,
	"won't": true, "wont": true, "can't": true, "cant": true, "shouldn't": true}

// answerWords is the answer lower-cased, split into words without punctuation.
func answerWords(s string) []string {
	var out []string
	for _, f := range strings.Fields(strings.ToLower(strings.NewReplacer("’", "'").Replace(s))) {
		if w := strings.Trim(f, ".,!?;:\"'"); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// answerVerdict reads an answer as a yes, a no, or neither. A negation
// anywhere makes it a no; a yes needs a yes word first (or the recommended
// answer verbatim) and no negation.
func answerVerdict(answer, recommended string) (yes, no bool) {
	words := answerWords(answer)
	if len(words) == 0 {
		return false, false
	}
	for _, w := range words {
		if negations[w] {
			return false, true
		}
	}
	if noWords[words[0]] {
		return false, true
	}
	rec := recommended != "" && strings.EqualFold(strings.TrimSpace(answer), strings.TrimSpace(recommended))
	return yesWords[words[0]] || rec, false
}

var handleRe = regexp.MustCompile(`(?:^|[^\w@])(@[A-Za-z0-9._-]+)`)

// handoff is the one @handle an answer hands the next step to ("Yes, ask
// @milo"); none, or more than one, hands nothing on. A no never does.
func handoff(answer string) (string, bool) {
	found := map[string]bool{}
	var h string
	for _, m := range handleRe.FindAllStringSubmatch(answer, -1) {
		h = strings.ToLower(strings.TrimRight(m[1], "."))
		found[h] = true
	}
	if len(found) != 1 {
		return "", false
	}
	return h, true
}

// handoffStep is the answer as a step: "Yes, ask @milo" → "Ask @milo".
func handoffStep(answer string) string {
	s := strings.TrimSpace(answer)
	for _, yes := range []string{"yes,", "yes", "ok,", "ok", "sure,", "sure"} {
		if len(s) > len(yes) && strings.EqualFold(s[:len(yes)], yes) && !isWordByte(s[len(yes)]) {
			s = strings.TrimSpace(s[len(yes):])
			break
		}
	}
	if s == "" {
		return strings.TrimSpace(answer)
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// AskAnswer is afi.ask.answer: the answer closes the Ask, the thread's
// state is recomputed (an answer that names one @handle hands the next step
// to them, so the thread waits on them), and trust learns from it when the Ask names an
// action type: a yes (or the recommended answer) is an approval (always
// when the person said so), a no or any negation is a demotion. No Actor runs: Afi never
// acts on another person here, so there is no receipt.
func (b *Brain) AskAnswer(ctx context.Context, scope ab.Scope, p wire.AskAnswerParams) (wire.AskAnswered, error) {
	if err := checkScope(scope); err != nil {
		return wire.AskAnswered{}, err
	}
	a, err := b.st.GetAsk(ctx, scope, p.AskID)
	if err != nil {
		return wire.AskAnswered{}, err
	}
	if _, err := b.thread(ctx, scope, a.TopicID); err != nil {
		return wire.AskAnswered{}, err
	}
	if _, err := b.st.AnswerAsk(ctx, scope, a.ID, p.Answer); err != nil {
		return wire.AskAnswered{}, err
	}
	if a.ActionType != "" {
		yes, no := answerVerdict(p.Answer, a.Recommended)
		switch {
		case yes:
			_, err = b.st.RecordApproval(ctx, scope, a.ActionType, p.Always)
		case no:
			_, err = b.st.Demote(ctx, scope, a.ActionType, store.PolicyDismissal)
		}
		if err != nil {
			return wire.AskAnswered{}, err
		}
	}
	t, err := b.thread(ctx, scope, a.TopicID)
	if err != nil {
		return wire.AskAnswered{}, err
	}
	// A home-chat question (a channel proposal) is not its anchor thread's:
	// answering it leaves the thread as it was.
	if t.State.Open() && !store.HomeAsk(a.Kind) {
		next := t.Next
		if _, no := answerVerdict(p.Answer, a.Recommended); !no {
			if h, ok := handoff(p.Answer); ok {
				next = ab.Next{Step: handoffStep(p.Answer), Owner: h}
			}
		}
		want := store.DeriveState(t.Kind, t.NeedsYou > 0, next, b.now())
		// The chosen answer finishes the case (triage named it among the
		// answers that close it) and nothing else waits on you: you
		// resolved it (AFI-ARCHITECTURE §1, "resolve (you or a resolving
		// signal)").
		if t.NeedsYou == 0 && closes(a, p.Answer) {
			want = ab.StateResolved
		}
		if want != t.State || next != t.Next {
			if _, err := b.st.UpdateTopic(ctx, scope, t.ID, t.Rev, func(x *ab.Topic) error {
				x.State, x.Next = want, next
				return nil
			}); err != nil {
				return wire.AskAnswered{}, err
			}
		}
	}
	row, err := b.threadRow(ctx, scope, t.ID)
	return wire.AskAnswered{Thread: row}, err
}

// closes reports whether answer is one of the Ask's options that finish its
// case.
func closes(a store.Ask, answer string) bool {
	answer = strings.TrimSpace(answer)
	for _, o := range a.ClosesOn {
		if strings.EqualFold(strings.TrimSpace(o), answer) {
			return true
		}
	}
	return false
}

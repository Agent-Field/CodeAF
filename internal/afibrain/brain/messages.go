package brain

// messages.go is wire.Messages: replies, threads and reactions on Afi's
// conversations (hello feature afi.messages). The store keeps the messages
// (store/messages.go); here are the rules: who a conversation is, when Afi
// answers and with what context, and what a reaction on Afi teaches.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var _ wire.Messages = (*Brain)(nil)

// ActionAfiMessage is the action a reaction on an Afi message teaches about:
// Afi's messages in one conversation. Match holds "conv". A reaction that
// means confirm records it as an answer would (effect act); one that means
// less records it as a dismissal would (effect suppress).
const ActionAfiMessage = "afi_message"

// ActReact is the typed user act a reaction on an Afi message is.
const ActReact = "react"

// Context sizes for an answer in a conversation.
const (
	convRecent    = 6   // top-level messages before a channel post
	convEarlier   = 12  // replies before a thread reply
	quoteSnipRune = 200 // how much of a root an also-sent reply quotes
)

const systemMessages = `You are Afi, the person's chief of staff, answering in a conversation.
` + voiceRules + `
Use only the conversation and memory given. When a quote is given, answer about exactly the quoted text.
If something is not known, say so instead of guessing.
If the message needs no answer (a thanks, an ok, a goodbye), answer with only 👍.`

// ackEmoji is Afi's answer to a message that needs no words (a thanks, an
// ok): a 👍 on it, never a canned line.
const ackEmoji = "👍"

// ackWords are the words a message that only acknowledges is made of.
var ackWords = map[string]bool{
	"ok": true, "okay": true, "k": true, "kk": true, "thanks": true, "thank": true, "you": true, "thx": true, "ty": true,
	"cheers": true, "great": true, "cool": true, "nice": true, "perfect": true, "got": true, "it": true, "sounds": true,
	"good": true, "noted": true, "awesome": true, "so": true, "much": true, "a": true, "lot": true, "afi": true,
	"will": true, "do": true, "bye": true, "later": true, "see": true, "ya": true, "alright": true, "all": true, "right": true,
}

// isAcknowledgement says a message only thanks or acknowledges ("ok
// thanks", "great, thank you!", "👍"): at most six such words and emoji, and
// at least one of them.
func isAcknowledgement(text string) bool {
	words := 0
	for _, f := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	}) {
		switch {
		case ackWords[f]:
			words++
		case strings.Trim(f, "👍🙏✅🎉🙌👌❤️") == "":
			words++
		default:
			return false
		}
	}
	return words > 0 && words <= 6
}

// answer is what Afi gives a message: words, or a 👍 on it (react).
type answer struct {
	text  string
	react bool
}

// mentionsAfi finds "@afi" as a word in a message.
var mentionsAfi = regexp.MustCompile(`(?i)(^|[^\w@])@afi\b`)

// conv resolves a conversation: home (nil channel) or an existing channel
// in scope. Anything else is ErrNotFound.
func (b *Brain) conv(ctx context.Context, scope ab.Scope, conv string) (*ab.Topic, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	if conv == wire.ConvHome {
		return nil, nil
	}
	id, ok := strings.CutPrefix(conv, wire.ConvChannelPrefix)
	if !ok || id == "" {
		return nil, fmt.Errorf("afibrain: no conversation %q: %w", conv, store.ErrNotFound)
	}
	c, err := b.channel(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// heldOrNamed reads a message's author and text: an engine-held message's own, else (a
// desk-held home message) the one the desk named. A channel holds all its
// messages, so a missing one there is ErrNotFound.
func (b *Brain) heldOrNamed(ctx context.Context, scope ab.Scope, ch *ab.Topic, conv, id, author, text string) (*store.Message, wire.ThreadRoot, error) {
	m, err := b.st.GetMessage(ctx, scope, conv, id)
	switch {
	case err == nil:
		return &m, wire.ThreadRoot{Author: m.Author, Text: m.Text}, nil
	case !errors.Is(err, store.ErrNotFound):
		return nil, wire.ThreadRoot{}, err
	case ch != nil:
		return nil, wire.ThreadRoot{}, err
	}
	return nil, wire.ThreadRoot{Author: strings.TrimSpace(author), Text: strings.TrimSpace(text)}, nil
}

// convPrompt is what an answer in a conversation sees.
type convPrompt struct {
	where   string
	root    *wire.ThreadRoot
	earlier []store.Message
	quote   *wire.Quote
	memory  []string
	// threads is a channel's threads, one line each; nil outside a channel.
	threads []string
}

func (p convPrompt) render(message string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "Conversation: %s\n", p.where)
	if p.threads != nil {
		if len(p.threads) == 0 {
			fmt.Fprintf(&s, "Threads in %s: none yet. Only these are what %s holds; never name others.\n", p.where, p.where)
		} else {
			fmt.Fprintf(&s, "Threads in %s (Only these are what it holds; never name others):\n", p.where)
			for _, t := range p.threads {
				fmt.Fprintf(&s, "- %s\n", t)
			}
		}
	}
	if p.root != nil && p.root.Text != "" {
		fmt.Fprintf(&s, "Thread started by %s: %s\n", authorName(p.root.Author), p.root.Text)
	}
	if len(p.earlier) > 0 {
		if p.root != nil {
			s.WriteString("Earlier in the thread:\n")
		} else {
			s.WriteString("Earlier in the conversation:\n")
		}
		for _, m := range p.earlier {
			if m.DeletedAt == nil && m.Text != "" {
				fmt.Fprintf(&s, "- %s: %s\n", authorName(m.Author), m.Text)
			}
		}
	}
	if p.quote != nil && p.quote.Text != "" {
		fmt.Fprintf(&s, "They quote (from %s): %q\nAnswer about exactly that quoted text.\n", authorName(p.quote.Author), p.quote.Text)
	}
	if len(p.memory) > 0 {
		s.WriteString("What Afi remembers:\n")
		for _, m := range p.memory {
			fmt.Fprintf(&s, "- %s\n", m)
		}
	}
	fmt.Fprintf(&s, "Message: %s\n", message)
	return s.String()
}

func authorName(a string) string {
	switch a {
	case ab.AuthorMe:
		return "the person"
	case ab.AuthorAfi:
		return "Afi"
	case "":
		return "someone"
	}
	return a
}

// answerIn composes Afi's answer in a conversation through the priced
// Completer, like a home message: words, or a 👍 when the message needs no
// words. When no answer can be composed it is a *wire.Unanswered, and
// nothing is posted in Afi's name.
func (b *Brain) answerIn(ctx context.Context, scope ab.Scope, conv string, p convPrompt, message string) (answer, error) {
	if isAcknowledgement(message) {
		return answer{react: true}, nil
	}
	if b.comp == nil {
		return answer{}, &wire.Unanswered{Reason: "no model is set up for Afi"}
	}
	mem, err := b.memoryLines(ctx, scope, nil, message)
	if err != nil {
		return answer{}, err
	}
	p.memory = mem
	user := p.render(message)
	text, err := b.completeIn(ctx, cassetteKey("message", conv, user), systemMessages, user)
	if err != nil {
		return answer{}, err
	}
	if text == "" || text == ackEmoji {
		return answer{react: true}, nil
	}
	return answer{text: text}, nil
}

// completeIn asks the Completer once, and once more naming the broken rule
// when the answer fails the Reply prose gate. An empty answer is "nothing to
// say". A model error or a second broken answer is a *wire.Unanswered with
// the reason in plain words.
func (b *Brain) completeIn(ctx context.Context, key, system, user string) (string, error) {
	req := wire.TextRequest{Key: key, System: system, User: user, MaxTokens: replyMax}
	for attempt := 0; attempt < 2; attempt++ {
		text, _, err := b.comp.Text(ctx, req)
		if err != nil {
			return "", &wire.Unanswered{Reason: strings.TrimPrefix(err.Error(), "afibrain: ")}
		}
		text = strings.TrimSpace(text)
		vs := voice.LintProse(text, voice.Reply, voice.ProseContext{})
		if len(vs) == 0 {
			return text, nil
		}
		parts := make([]string, len(vs))
		for i, v := range vs {
			parts[i] = v.String()
		}
		req.User = user + "\nYour last answer broke a rule (" + strings.Join(parts, "; ") + "). Answer again without breaking it.\n"
	}
	return "", &wire.Unanswered{Reason: "its answers kept breaking its writing rules"}
}

// lastMine is your latest message among ms with these words: the one a Retry
// answers again.
func lastMine(ms []store.Message, text string) (store.Message, bool) {
	for i := len(ms) - 1; i >= 0; i-- {
		if m := ms[i]; m.Author == ab.AuthorMe && m.DeletedAt == nil {
			return m, strings.TrimSpace(m.Text) == text
		}
	}
	return store.Message{}, false
}

// answerAfter keeps Afi's answer to mine: its words as a message, or its 👍
// on mine. An Unanswered comes back beside the messages already kept.
func (b *Brain) answerAfter(ctx context.Context, scope ab.Scope, conv, parentID string, mine store.Message, out []wire.Message, a answer, err error) ([]wire.Message, error) {
	if err != nil {
		var u *wire.Unanswered
		if errors.As(err, &u) {
			return out, err
		}
		return nil, err
	}
	if a.react {
		if _, err := b.st.React(ctx, scope, conv, mine.ID, ackEmoji, ab.AuthorAfi, true); err != nil {
			return nil, err
		}
		return out, nil
	}
	afi, err := b.st.AppendMessage(ctx, scope, store.Message{Conv: conv, ParentID: parentID, Author: ab.AuthorAfi, Text: a.text})
	if err != nil {
		return nil, err
	}
	return append(out, afi), nil
}

// channelThreads is one line per thread in the channel ("Title (needs you): fact"),
// at most convThreads of them in the channel page's order; nil for the home chat.
func (b *Brain) channelThreads(ctx context.Context, scope ab.Scope, ch *ab.Topic) ([]string, error) {
	if ch == nil {
		return nil, nil
	}
	v, err := b.Channel(ctx, scope, ch.ID)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range v.Threads {
		if len(out) == convThreads {
			break
		}
		line := r.Title
		if r.DotWord != "" {
			line += " (" + r.DotWord + ")"
		}
		if fact := segmentWords(r.Fact); fact != "" {
			line += ": " + fact
		}
		out = append(out, line)
	}
	return out, nil
}

// convThreads caps the channel threads an answer sees.
const convThreads = 12

func segmentWords(segs []ab.Segment) string {
	var s strings.Builder
	for _, g := range segs {
		switch {
		case g.Text != "":
			s.WriteString(g.Text)
		case g.Ref != nil:
			s.WriteString(g.Ref.Value)
		}
	}
	return strings.TrimSpace(s.String())
}

func lastN(ms []store.Message, n int) []store.Message {
	if len(ms) > n {
		return ms[len(ms)-n:]
	}
	return ms
}

func where(ch *ab.Topic) string {
	if ch == nil {
		return "the home chat with Afi"
	}
	return "#" + ch.Title
}

// MessagesMeta is afi.messages.meta.
func (b *Brain) MessagesMeta(ctx context.Context, scope ab.Scope, conv string, ids []string) (map[string]wire.MessageMeta, error) {
	if _, err := b.conv(ctx, scope, conv); err != nil {
		return nil, err
	}
	return b.st.MessagesMeta(ctx, scope, conv, ids)
}

// ChannelMessages is afi.channel.messages: a page of the channel's
// top-level messages, oldest first, with their meta.
func (b *Brain) ChannelMessages(ctx context.Context, scope ab.Scope, p wire.ChannelMessagesParams) (wire.ChannelMessages, error) {
	c, err := b.channel(ctx, scope, p.ID)
	if err != nil {
		return wire.ChannelMessages{}, err
	}
	conv := wire.ConvChannelPrefix + c.ID
	var before time.Time // zero: the newest page
	if p.BeforeAt != nil {
		before = *p.BeforeAt
	}
	ms, err := b.st.ConvMessages(ctx, scope, conv, before, p.Limit)
	if err != nil {
		return wire.ChannelMessages{}, err
	}
	return b.withMeta(ctx, scope, conv, ms)
}

func (b *Brain) withMeta(ctx context.Context, scope ab.Scope, conv string, ms []store.Message) (wire.ChannelMessages, error) {
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	meta, err := b.st.MessagesMeta(ctx, scope, conv, ids)
	if ms == nil {
		ms = []store.Message{}
	}
	return wire.ChannelMessages{Messages: ms, Meta: meta}, err
}

// ChannelPost is afi.channel.post: your message, then Afi's answer.
// Channels are single-person today (only you and Afi), so Afi answers every
// post; a post with a quote is answered about exactly the quoted text.
func (b *Brain) ChannelPost(ctx context.Context, scope ab.Scope, p wire.ChannelPostParams) ([]wire.Message, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return nil, errors.New("afibrain: a message is empty")
	}
	c, err := b.channel(ctx, scope, p.ID)
	if err != nil {
		return nil, err
	}
	conv := wire.ConvChannelPrefix + c.ID
	recent, err := b.st.ConvMessages(ctx, scope, conv, time.Time{}, convRecent)
	if err != nil {
		return nil, err
	}
	mine, again := lastMine(recent, text)
	if p.Retry && again {
		recent = recent[:len(recent)-1]
	} else if mine, err = b.st.AppendMessage(ctx, scope, store.Message{Conv: conv, Author: ab.AuthorMe, Text: text, Quote: p.Quote}); err != nil {
		return nil, err
	}
	threads, err := b.channelThreads(ctx, scope, &c)
	if err != nil {
		return nil, err
	}
	a, err := b.answerIn(ctx, scope, conv, convPrompt{where: where(&c), earlier: recent, quote: p.Quote, threads: threads}, text)
	return b.answerAfter(ctx, scope, conv, "", mine, []wire.Message{mine}, a, err)
}

// ThreadMessages is afi.thread.messages: a thread's replies, oldest first,
// with their meta, and its root when the engine holds it.
func (b *Brain) ThreadMessages(ctx context.Context, scope ab.Scope, p wire.ThreadMessagesParams) (wire.ThreadMessages, error) {
	ch, err := b.conv(ctx, scope, p.Conv)
	if err != nil {
		return wire.ThreadMessages{}, err
	}
	held, root, err := b.heldOrNamed(ctx, scope, ch, p.Conv, p.ParentID, "", "")
	if err != nil {
		return wire.ThreadMessages{}, err
	}
	replies, err := b.st.Replies(ctx, scope, p.Conv, p.ParentID)
	if err != nil {
		return wire.ThreadMessages{}, err
	}
	page, err := b.withMeta(ctx, scope, p.Conv, replies)
	out := wire.ThreadMessages{Replies: page.Messages, Meta: page.Meta}
	if held != nil {
		out.Root = &root
	}
	return out, err
}

// MessageReply is afi.message.reply: your reply, then Afi's when the reply
// mentions @afi or the thread's root is Afi's. Afi answers with the root,
// the earlier replies and the quote as context. alsoSend on a channel also
// posts the reply as a top-level message quoting the root (on home the desk
// sends it to Afi's chat itself).
func (b *Brain) MessageReply(ctx context.Context, scope ab.Scope, p wire.MessageReplyParams) ([]wire.Message, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return nil, errors.New("afibrain: a reply is empty")
	}
	ch, err := b.conv(ctx, scope, p.Conv)
	if err != nil {
		return nil, err
	}
	held, root, err := b.heldOrNamed(ctx, scope, ch, p.Conv, p.ParentID, p.ParentAuthor, p.ParentText)
	if err != nil {
		return nil, err
	}
	if held != nil && held.ParentID != "" {
		return nil, errors.New("afibrain: a thread reply cannot start a thread of its own")
	}
	earlier, err := b.st.Replies(ctx, scope, p.Conv, p.ParentID)
	if err != nil {
		return nil, err
	}
	mine, again := lastMine(earlier, text)
	retried := p.Retry && again
	if retried {
		earlier = earlier[:len(earlier)-1]
	} else if mine, err = b.st.AppendMessage(ctx, scope, store.Message{Conv: p.Conv, ParentID: p.ParentID, Author: ab.AuthorMe,
		Text: text, Quote: p.Quote, AlsoSent: p.AlsoSend}); err != nil {
		return nil, err
	}
	if p.AlsoSend && ch != nil && !retried {
		q := &wire.Quote{MessageID: p.ParentID, Text: snip(root.Text, quoteSnipRune), Author: root.Author}
		if _, err := b.st.AppendMessage(ctx, scope, store.Message{Conv: p.Conv, Author: ab.AuthorMe, Text: text, Quote: q}); err != nil {
			return nil, err
		}
	}
	out := []wire.Message{mine}
	if root.Author != ab.AuthorAfi && !mentionsAfi.MatchString(text) {
		return out, nil
	}
	threads, err := b.channelThreads(ctx, scope, ch)
	if err != nil {
		return nil, err
	}
	a, err := b.answerIn(ctx, scope, p.Conv, convPrompt{where: where(ch), root: &root, earlier: lastN(earlier, convEarlier), quote: p.Quote, threads: threads}, text)
	return b.answerAfter(ctx, scope, p.Conv, p.ParentID, mine, out, a, err)
}

func snip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max])) + "…"
}

// MessageQuote is afi.message.quote: the quote a desk-held home message
// carried.
func (b *Brain) MessageQuote(ctx context.Context, scope ab.Scope, p wire.MessageQuoteParams) error {
	if _, err := b.conv(ctx, scope, p.Conv); err != nil {
		return err
	}
	return b.st.SetQuote(ctx, scope, p.Conv, p.MessageID, p.Quote)
}

// MessageReact is afi.message.react: your emoji on or off. On an Afi
// message, a new reaction is the typed act react{emoji, message_id}, kept
// always; its meaning (the reaction-meanings table) teaches the way an
// answer (confirm) or a dismissal (less) does, and none teaches nothing.
// Taking a reaction back undoes nothing already learned.
func (b *Brain) MessageReact(ctx context.Context, scope ab.Scope, p wire.MessageReactParams) (wire.MessageMeta, error) {
	ch, err := b.conv(ctx, scope, p.Conv)
	if err != nil {
		return wire.MessageMeta{}, err
	}
	_, msg, err := b.heldOrNamed(ctx, scope, ch, p.Conv, p.MessageID, p.MessageAuthor, p.MessageText)
	if err != nil {
		return wire.MessageMeta{}, err
	}
	before, err := b.st.MessagesMeta(ctx, scope, p.Conv, []string{p.MessageID})
	if err != nil {
		return wire.MessageMeta{}, err
	}
	meta, err := b.st.React(ctx, scope, p.Conv, p.MessageID, p.Emoji, ab.AuthorMe, p.On)
	if err != nil || !p.On || msg.Author != ab.AuthorAfi || reacted(before[p.MessageID], p.Emoji) {
		return meta, err
	}
	return meta, b.learnReaction(ctx, scope, p.Conv, p.MessageID, p.Emoji)
}

func reacted(m wire.MessageMeta, emoji string) bool {
	for _, g := range m.Reactions {
		if g.Emoji == emoji {
			return g.Mine
		}
	}
	return false
}

func (b *Brain) learnReaction(ctx context.Context, scope ab.Scope, conv, messageID, emoji string) error {
	meaning, err := b.st.ReactionMeaning(ctx, scope, emoji)
	if err != nil {
		return err
	}
	if err := b.st.RecordMessageAct(ctx, scope, store.MessageAct{Kind: ActReact, Conv: conv, MessageID: messageID, Emoji: emoji, Meaning: meaning}); err != nil {
		return err
	}
	pol := store.Policy{ActionType: ActionAfiMessage, Match: map[string]string{"conv": conv}}
	switch meaning {
	case store.MeaningConfirm:
		pol.Effect, pol.Origin = store.EffectAct, store.PolicyAnswer
	case store.MeaningLess:
		pol.Effect, pol.Origin = store.EffectSuppress, store.PolicyDismissal
	default:
		return nil
	}
	_, err = b.st.RecordPolicy(ctx, scope, pol)
	return err
}

// MessageEdit is afi.message.edit: your own engine-held message only.
func (b *Brain) MessageEdit(ctx context.Context, scope ab.Scope, p wire.MessageEditParams) (wire.Message, error) {
	if _, err := b.conv(ctx, scope, p.Conv); err != nil {
		return wire.Message{}, err
	}
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return wire.Message{}, errors.New("afibrain: a message is empty")
	}
	return b.st.EditMessage(ctx, scope, p.Conv, p.ID, ab.AuthorMe, text)
}

// MessageDelete is afi.message.delete: your own; it keeps its place.
func (b *Brain) MessageDelete(ctx context.Context, scope ab.Scope, p wire.MessageDeleteParams) error {
	if _, err := b.conv(ctx, scope, p.Conv); err != nil {
		return err
	}
	return b.st.DeleteMessage(ctx, scope, p.Conv, p.ID, ab.AuthorMe)
}

// ReactionMeanings is afi.reactions.meanings.
func (b *Brain) ReactionMeanings(ctx context.Context, scope ab.Scope) ([]wire.ReactionMeaning, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	return b.st.ReactionMeanings(ctx, scope)
}

// SetReactionMeaning is afi.reactions.meanings.set.
func (b *Brain) SetReactionMeaning(ctx context.Context, scope ab.Scope, p wire.ReactionMeaningParams) ([]wire.ReactionMeaning, error) {
	if err := checkScope(scope); err != nil {
		return nil, err
	}
	return b.st.SetReactionMeaning(ctx, scope, p.Emoji, p.Meaning)
}

// ChannelSteered keeps a steer in the channel's message stream: your words
// (none after an approval), then Afi's change line (none when nothing
// changed).
func (b *Brain) ChannelSteered(ctx context.Context, scope ab.Scope, channelID, text, change string) error {
	c, err := b.channel(ctx, scope, channelID)
	if err != nil {
		return err
	}
	conv := wire.ConvChannelPrefix + c.ID
	if text = strings.TrimSpace(text); text != "" {
		if _, err := b.st.AppendMessage(ctx, scope, store.Message{Conv: conv, Author: ab.AuthorMe, Text: text}); err != nil {
			return err
		}
	}
	if change = strings.TrimSpace(change); change != "" {
		if _, err := b.st.AppendMessage(ctx, scope, store.Message{Conv: conv, Author: ab.AuthorAfi, Text: change}); err != nil {
			return err
		}
	}
	return nil
}

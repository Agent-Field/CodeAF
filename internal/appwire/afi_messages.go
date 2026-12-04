package appwire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	afiwire "github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// AFI MESSAGES (hello feature "afi.messages"): replies, threads and
// reactions on Afi's conversations, served by the same brain as afi.topics
// and advertised exactly with it when that brain serves afiwire.Messages.
// A conversation is conv: "home" (its top-level messages are the desk's) or
// "channel:<id>". Every write announces afi.messages.changed; the desk reads
// again. A change to someone else's message is forbidden.

// EventAfiMessagesChanged says a conversation's messages changed: a post, a
// reply, a quote, a reaction, an edit or a delete.
const EventAfiMessagesChanged = "afi.messages.changed"

// AfiMessagesChanged is afi.messages.changed: the conversation, and the
// message and thread root when one write names them.
type AfiMessagesChanged struct {
	Conv      string `json:"conv"`
	MessageID string `json:"messageId,omitempty"`
	ParentID  string `json:"parentId,omitempty"`
}

// AfiMessagesNotifier is an engine that announces afi.messages.changed.
type AfiMessagesNotifier interface {
	AfiMessagesChanged(AfiMessagesChanged)
}

// Bounds on what the message methods take.
const (
	afiMetaIDsMax   = 500
	afiMessagePage  = 50
	afiMessagesMax  = 200
	afiEmojiMax     = 64
	afiAuthorMax    = 64
	afiAsideTextMax = ActionTextMax
)

// messagesAnswer is a post's or reply's answer: an Unanswered is not an
// error to the caller but the reason beside the messages kept.
func messagesAnswer(out []afiwire.Message, err error) (*AfiMessagesAnswer, error) {
	var u *afiwire.Unanswered
	if errors.As(err, &u) {
		return &AfiMessagesAnswer{Messages: nonNil(out), Unanswered: u.Reason}, nil
	}
	return &AfiMessagesAnswer{Messages: nonNil(out)}, err
}

// Params and answers of the message methods the wire shapes do not name.
type (
	AfiMetaParams struct {
		Conv string   `json:"conv"`
		IDs  []string `json:"ids"`
	}
	AfiMetaAnswer struct {
		Meta map[string]afiwire.MessageMeta `json:"meta"`
	}
	AfiMessagesAnswer struct {
		Messages []afiwire.Message `json:"messages"`
		// Unanswered says why Afi did not answer (afiwire.Unanswered); the
		// messages kept are still in Messages.
		Unanswered string `json:"unanswered,omitempty"`
	}
	AfiMessageAnswer struct {
		Message afiwire.Message `json:"message"`
	}
	AfiMessageMetaAnswer struct {
		Meta afiwire.MessageMeta `json:"meta"`
	}
	AfiMeaningsAnswer struct {
		Meanings []afiwire.ReactionMeaning `json:"meanings"`
	}
)

// withAfiMessagesFeature asks the question afiMessagesOf answers (a brain that
// is on and serves messages) without building its refusal: the hello is made
// for every connection and an engine without a brain would pay two allocations
// for an error it throws away, which is what the hello allocation law counts.
func withAfiMessagesFeature(h Hello, e Engine) Hello {
	if b, ok := e.(afiBrainBackend); ok {
		if brain, on := b.AfiBrain(); on && brain != nil {
			if _, serves := brain.(afiwire.Messages); serves {
				return withFeature(h, afiwire.MessagesFeature)
			}
		}
	}
	return h
}

// afiMessagesOf is the engine's brain as a messages server, or the refusal
// an old, off or message-less engine gets.
func afiMessagesOf(e Engine, method string) (afiwire.Messages, error) {
	brain, err := afiBrainOf(e, method)
	if err != nil {
		return nil, err
	}
	if m, ok := brain.(afiwire.Messages); ok {
		return m, nil
	}
	return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", method)
}

func afiMessagesChanged(e Engine, ev AfiMessagesChanged) {
	if n, ok := e.(AfiMessagesNotifier); ok && ev.Conv != "" {
		n.AfiMessagesChanged(ev)
	}
}

func afiMessagesError(err error) error {
	if errors.Is(err, store.ErrNotYours) {
		return Errorf(CodeForbidden, "%s", strings.TrimPrefix(err.Error(), "afibrain: "))
	}
	return afiError(err)
}

// afiMsgCall runs one messages call in the personal scope, maps its
// refusal, and announces what changed when changed names a conversation.
func afiMsgCall[P, R any](name string, within time.Duration, check func(P) error,
	run func(context.Context, afiwire.Messages, P) (*R, error), changed func(P, *R) AfiMessagesChanged) method {
	return typed(func(e Engine, p P) (*R, error) {
		m, err := afiMessagesOf(e, name)
		if err != nil {
			return nil, err
		}
		if check != nil {
			if err := check(p); err != nil {
				return nil, err
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), within)
		defer cancel()
		out, err := run(ctx, m, p)
		if err != nil {
			return nil, afiMessagesError(err)
		}
		if changed != nil {
			afiMessagesChanged(e, changed(p, out))
		}
		return out, nil
	})
}

func checkConv(conv string) error {
	if conv == afiwire.ConvHome {
		return nil
	}
	if id, ok := strings.CutPrefix(conv, afiwire.ConvChannelPrefix); ok && afiID("conv", id) == nil {
		return nil
	}
	return Errorf(CodeBadParams, "conv is %q or %q followed by a channel id", afiwire.ConvHome, afiwire.ConvChannelPrefix)
}

// checkAuthor: "me", "afi" or an @handle; empty when optional.
func checkAuthor(field, a string, optional bool) error {
	switch {
	case a == "" && optional, a == "me", a == "afi":
		return nil
	case strings.HasPrefix(a, "@") && len(a) > 1 && len(a) <= afiAuthorMax && !strings.ContainsAny(a, " \t\r\n") && noControl(a):
		return nil
	}
	return Errorf(CodeBadParams, "%s is me, afi or an @handle", field)
}

func checkQuote(q *afiwire.Quote) error {
	if q == nil {
		return nil
	}
	if err := afiID("quote.messageId", q.MessageID); err != nil {
		return err
	}
	if err := afiText("quote.text", q.Text, ActionTextMax); err != nil {
		return err
	}
	if (q.Start != nil && *q.Start < 0) || (q.End != nil && *q.End < 0) || (q.Start != nil && q.End != nil && *q.Start > *q.End) {
		return Errorf(CodeBadParams, "quote.start and quote.end are offsets, start before end")
	}
	return checkAuthor("quote.author", q.Author, true)
}

func checkEmoji(e string) error {
	if e == "" || len(e) > afiEmojiMax || strings.ContainsAny(e, " \t\r\n") || !noControl(e) {
		return Errorf(CodeBadParams, "emoji is one emoji of at most %d bytes", afiEmojiMax)
	}
	return nil
}

func checkOptionalText(field, text string) error {
	if len(text) > afiAsideTextMax || !noControl(text) {
		return Errorf(CodeBadParams, "%s is at most %d bytes", field, afiAsideTextMax)
	}
	return nil
}

func checkAll(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func nonNilMeta(m afiwire.MessageMeta) afiwire.MessageMeta {
	m.Reactions = nonNil(m.Reactions)
	for i := range m.Reactions {
		m.Reactions[i].By = nonNil(m.Reactions[i].By)
	}
	if m.Thread != nil {
		m.Thread.People = nonNil(m.Thread.People)
	}
	return m
}

func nonNilMetas(in map[string]afiwire.MessageMeta) map[string]afiwire.MessageMeta {
	out := make(map[string]afiwire.MessageMeta, len(in))
	for id, m := range in {
		out[id] = nonNilMeta(m)
	}
	return out
}

// afiSteerMirror wraps afi.channel.steer and afi.channel.approve (served
// from afi_brain.go, whose init runs first): after a steer, or an approval
// that changed the job, your words and Afi's change line join the channel's
// message stream and the change is announced. The steer has already
// happened, so keeping it in the stream is best effort.
func afiSteerMirror(name string, words func(raw json.RawMessage) (id, text string, ok bool)) {
	inner := methods[name]
	if inner.call == nil {
		panic(fmt.Sprintf("appwire: %s must be registered before its message mirror", name))
	}
	call := inner.call
	inner.call = func(e Engine, raw json.RawMessage) (any, error) {
		out, err := call(e, raw)
		if err != nil {
			return out, err
		}
		ans, _ := out.(*AfiSteerAnswer)
		id, text, ok := words(raw)
		m, merr := afiMessagesOf(e, name)
		if ans == nil || !ok || merr != nil || (text == "" && ans.Change == "") {
			return out, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), afiReadWithin)
		defer cancel()
		if m.ChannelSteered(ctx, personal, id, text, ans.Change) == nil {
			afiMessagesChanged(e, AfiMessagesChanged{Conv: afiwire.ConvChannelPrefix + id})
		}
		return out, err
	}
	methods[name] = inner
}

func init() {
	eventShapes[EventAfiMessagesChanged] = reflect.TypeFor[AfiMessagesChanged]()

	afiSteerMirror("afi.channel.steer", func(raw json.RawMessage) (string, string, bool) {
		var p AfiTextParams
		if json.Unmarshal(raw, &p) != nil {
			return "", "", false
		}
		return p.ID, p.Text, true
	})
	afiSteerMirror("afi.channel.approve", func(raw json.RawMessage) (string, string, bool) {
		var p afiwire.ChannelApproveParams
		if json.Unmarshal(raw, &p) != nil {
			return "", "", false
		}
		return p.ID, "", p.Approve
	})

	methods["afi.messages.meta"] = afiMsgCall("afi.messages.meta", afiReadWithin,
		func(p AfiMetaParams) error {
			if err := checkConv(p.Conv); err != nil {
				return err
			}
			if len(p.IDs) > afiMetaIDsMax {
				return Errorf(CodeBadParams, "ids is at most %d ids", afiMetaIDsMax)
			}
			for _, id := range p.IDs {
				if err := afiID("ids", id); err != nil {
					return err
				}
			}
			return nil
		},
		func(ctx context.Context, m afiwire.Messages, p AfiMetaParams) (*AfiMetaAnswer, error) {
			meta, err := m.MessagesMeta(ctx, personal, p.Conv, p.IDs)
			return &AfiMetaAnswer{Meta: nonNilMetas(meta)}, err
		}, nil)
	methods["afi.channel.messages"] = afiMsgCall("afi.channel.messages", afiReadWithin,
		func(p afiwire.ChannelMessagesParams) error {
			if p.Limit < 0 || p.Limit > afiMessagesMax {
				return Errorf(CodeBadParams, "limit is at most %d", afiMessagesMax)
			}
			return afiID("id", p.ID)
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.ChannelMessagesParams) (*afiwire.ChannelMessages, error) {
			if p.Limit == 0 {
				p.Limit = afiMessagePage
			}
			out, err := m.ChannelMessages(ctx, personal, p)
			out.Messages, out.Meta = nonNil(out.Messages), nonNilMetas(out.Meta)
			return &out, err
		}, nil)
	methods["afi.channel.post"] = afiMsgCall("afi.channel.post", afiModelWithin,
		func(p afiwire.ChannelPostParams) error {
			return checkAll(afiID("id", p.ID), afiText("text", p.Text, ActionTextMax), checkQuote(p.Quote))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.ChannelPostParams) (*AfiMessagesAnswer, error) {
			out, err := m.ChannelPost(ctx, personal, p)
			return messagesAnswer(out, err)
		},
		func(p afiwire.ChannelPostParams, a *AfiMessagesAnswer) AfiMessagesChanged {
			ev := AfiMessagesChanged{Conv: afiwire.ConvChannelPrefix + p.ID}
			if len(a.Messages) > 0 {
				ev.MessageID = a.Messages[0].ID
			}
			return ev
		})
	methods["afi.thread.messages"] = afiMsgCall("afi.thread.messages", afiReadWithin,
		func(p afiwire.ThreadMessagesParams) error {
			return checkAll(checkConv(p.Conv), afiID("parentId", p.ParentID))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.ThreadMessagesParams) (*afiwire.ThreadMessages, error) {
			out, err := m.ThreadMessages(ctx, personal, p)
			out.Replies, out.Meta = nonNil(out.Replies), nonNilMetas(out.Meta)
			return &out, err
		}, nil)
	methods["afi.message.reply"] = afiMsgCall("afi.message.reply", afiModelWithin,
		func(p afiwire.MessageReplyParams) error {
			return checkAll(checkConv(p.Conv), afiID("parentId", p.ParentID), afiText("text", p.Text, ActionTextMax), checkQuote(p.Quote),
				checkAuthor("parentAuthor", p.ParentAuthor, true), checkOptionalText("parentText", p.ParentText))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.MessageReplyParams) (*AfiMessagesAnswer, error) {
			out, err := m.MessageReply(ctx, personal, p)
			return messagesAnswer(out, err)
		},
		func(p afiwire.MessageReplyParams, a *AfiMessagesAnswer) AfiMessagesChanged {
			ev := AfiMessagesChanged{Conv: p.Conv, ParentID: p.ParentID}
			if len(a.Messages) > 0 {
				ev.MessageID = a.Messages[0].ID
			}
			return ev
		})
	methods["afi.message.quote"] = afiMsgCall("afi.message.quote", afiReadWithin,
		func(p afiwire.MessageQuoteParams) error {
			return checkAll(checkConv(p.Conv), afiID("messageId", p.MessageID), checkQuote(&p.Quote))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.MessageQuoteParams) (*Empty, error) {
			return done(m.MessageQuote(ctx, personal, p))
		},
		func(p afiwire.MessageQuoteParams, _ *Empty) AfiMessagesChanged {
			return AfiMessagesChanged{Conv: p.Conv, MessageID: p.MessageID}
		})
	methods["afi.message.react"] = afiMsgCall("afi.message.react", afiReadWithin,
		func(p afiwire.MessageReactParams) error {
			return checkAll(checkConv(p.Conv), afiID("messageId", p.MessageID), checkEmoji(p.Emoji),
				checkAuthor("messageAuthor", p.MessageAuthor, true), checkOptionalText("messageText", p.MessageText))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.MessageReactParams) (*AfiMessageMetaAnswer, error) {
			meta, err := m.MessageReact(ctx, personal, p)
			return &AfiMessageMetaAnswer{Meta: nonNilMeta(meta)}, err
		},
		func(p afiwire.MessageReactParams, _ *AfiMessageMetaAnswer) AfiMessagesChanged {
			return AfiMessagesChanged{Conv: p.Conv, MessageID: p.MessageID}
		})
	methods["afi.message.edit"] = afiMsgCall("afi.message.edit", afiReadWithin,
		func(p afiwire.MessageEditParams) error {
			return checkAll(checkConv(p.Conv), afiID("id", p.ID), afiText("text", p.Text, ActionTextMax))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.MessageEditParams) (*AfiMessageAnswer, error) {
			msg, err := m.MessageEdit(ctx, personal, p)
			return &AfiMessageAnswer{Message: msg}, err
		},
		func(p afiwire.MessageEditParams, a *AfiMessageAnswer) AfiMessagesChanged {
			return AfiMessagesChanged{Conv: p.Conv, MessageID: p.ID, ParentID: a.Message.ParentID}
		})
	methods["afi.message.delete"] = afiMsgCall("afi.message.delete", afiReadWithin,
		func(p afiwire.MessageDeleteParams) error {
			return checkAll(checkConv(p.Conv), afiID("id", p.ID))
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.MessageDeleteParams) (*Empty, error) {
			return done(m.MessageDelete(ctx, personal, p))
		},
		func(p afiwire.MessageDeleteParams, _ *Empty) AfiMessagesChanged {
			return AfiMessagesChanged{Conv: p.Conv, MessageID: p.ID}
		})
	methods["afi.reactions.meanings"] = afiMsgCall("afi.reactions.meanings", afiReadWithin, nil,
		func(ctx context.Context, m afiwire.Messages, _ AfiEmpty) (*AfiMeaningsAnswer, error) {
			out, err := m.ReactionMeanings(ctx, personal)
			return &AfiMeaningsAnswer{Meanings: nonNil(out)}, err
		}, nil)
	methods["afi.reactions.meanings.set"] = afiMsgCall("afi.reactions.meanings.set", afiReadWithin,
		func(p afiwire.ReactionMeaningParams) error {
			if err := checkEmoji(p.Emoji); err != nil {
				return err
			}
			if !store.ValidMeaning(p.Meaning) {
				return Errorf(CodeBadParams, "meaning is confirm, less or none")
			}
			return nil
		},
		func(ctx context.Context, m afiwire.Messages, p afiwire.ReactionMeaningParams) (*AfiMeaningsAnswer, error) {
			out, err := m.SetReactionMeaning(ctx, personal, p)
			return &AfiMeaningsAnswer{Meanings: nonNil(out)}, err
		}, nil)
}

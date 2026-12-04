package wire

import (
	"context"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// MessagesFeature is the hello feature word for replies, threads and
// reactions on Afi's conversations. It is served by the same brain as
// Feature and advertised exactly when Feature is.
const MessagesFeature = "afi.messages"

// Where a message lives. ConvHome is Afi's home chat, whose top-level
// messages are the desk's; a channel's conv is ConvChannelPrefix + its id,
// and the engine holds its top-level messages.
const (
	ConvHome          = "home"
	ConvChannelPrefix = "channel:"
)

// The message shapes are the store's.
type (
	Message         = store.Message
	Quote           = store.Quote
	ReactionGroup   = store.ReactionGroup
	ThreadLine      = store.ThreadLine
	MessageMeta     = store.MessageMeta
	ReactionMeaning = store.ReactionMeaning
)

// Params and answers of the message methods.
type (
	ChannelMessagesParams struct {
		ID       string     `json:"id"`
		BeforeAt *time.Time `json:"beforeAt,omitempty"`
		Limit    int        `json:"limit,omitempty"`
	}
	ChannelMessages struct {
		Messages []Message              `json:"messages"`
		Meta     map[string]MessageMeta `json:"meta"`
	}
	ChannelPostParams struct {
		ID    string `json:"id"`
		Text  string `json:"text"`
		Quote *Quote `json:"quote,omitempty"`
		// Retry asks Afi to answer your last message again (its answer
		// failed): the message is not kept a second time.
		Retry bool `json:"retry,omitempty"`
	}
	ThreadMessagesParams struct {
		Conv     string `json:"conv"`
		ParentID string `json:"parentId"`
	}
	// ThreadRoot is an engine-held thread root's author and text.
	ThreadRoot struct {
		Author string `json:"author"`
		Text   string `json:"text"`
	}
	ThreadMessages struct {
		Replies []Message              `json:"replies"`
		Meta    map[string]MessageMeta `json:"meta"`
		Root    *ThreadRoot            `json:"root,omitempty"`
	}
	MessageReplyParams struct {
		Conv     string `json:"conv"`
		ParentID string `json:"parentId"`
		Text     string `json:"text"`
		Quote    *Quote `json:"quote,omitempty"`
		AlsoSend bool   `json:"alsoSend,omitempty"`
		// ParentAuthor and ParentText describe a desk-held root (home); an
		// engine-held root is read from the store instead.
		ParentAuthor string `json:"parentAuthor,omitempty"`
		ParentText   string `json:"parentText,omitempty"`
		// Retry asks Afi to answer your last reply here again (its answer
		// failed): the reply is not kept a second time.
		Retry bool `json:"retry,omitempty"`
	}
	MessageQuoteParams struct {
		Conv      string `json:"conv"`
		MessageID string `json:"messageId"`
		Quote     Quote  `json:"quote"`
	}
	MessageReactParams struct {
		Conv      string `json:"conv"`
		MessageID string `json:"messageId"`
		Emoji     string `json:"emoji"`
		On        bool   `json:"on"`
		// MessageAuthor and MessageText describe a desk-held message; an
		// engine-held one is read from the store instead.
		MessageAuthor string `json:"messageAuthor,omitempty"`
		MessageText   string `json:"messageText,omitempty"`
	}
	MessageEditParams struct {
		Conv string `json:"conv"`
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	MessageDeleteParams struct {
		Conv string `json:"conv"`
		ID   string `json:"id"`
	}
	ReactionMeaningParams struct {
		Emoji   string `json:"emoji"`
		Meaning string `json:"meaning"`
	}
)

// Unanswered is returned, next to the messages kept, when Afi could not
// compose an answer: no model, a refused price, a failed call, or two
// answers that broke its rules. Nothing is posted in Afi's name; the desk
// says what went wrong and offers Retry.
type Unanswered struct{ Reason string }

func (u *Unanswered) Error() string { return "afibrain: Afi couldn't answer: " + u.Reason }

// Messages answers the afi.messages methods. The brain implements it next
// to Brain; an engine whose brain does not serves none of them. Scope is
// always the caller's. Errors: store.ErrNotFound (unknown conversation or
// message), store.ErrNotYours (a change to someone else's message).
type Messages interface {
	MessagesMeta(ctx context.Context, scope ab.Scope, conv string, ids []string) (map[string]MessageMeta, error)
	ChannelMessages(ctx context.Context, scope ab.Scope, p ChannelMessagesParams) (ChannelMessages, error)
	// ChannelPost keeps your message, then Afi's answer when it answers.
	ChannelPost(ctx context.Context, scope ab.Scope, p ChannelPostParams) ([]Message, error)
	ThreadMessages(ctx context.Context, scope ab.Scope, p ThreadMessagesParams) (ThreadMessages, error)
	// MessageReply keeps your reply, then Afi's when it answers.
	MessageReply(ctx context.Context, scope ab.Scope, p MessageReplyParams) ([]Message, error)
	MessageQuote(ctx context.Context, scope ab.Scope, p MessageQuoteParams) error
	MessageReact(ctx context.Context, scope ab.Scope, p MessageReactParams) (MessageMeta, error)
	MessageEdit(ctx context.Context, scope ab.Scope, p MessageEditParams) (Message, error)
	MessageDelete(ctx context.Context, scope ab.Scope, p MessageDeleteParams) error
	ReactionMeanings(ctx context.Context, scope ab.Scope) ([]ReactionMeaning, error)
	SetReactionMeaning(ctx context.Context, scope ab.Scope, p ReactionMeaningParams) ([]ReactionMeaning, error)
	// ChannelSteered keeps a steer of an agent channel in its message
	// stream: your words (empty after an approval), then Afi's change line.
	ChannelSteered(ctx context.Context, scope ab.Scope, channelID, text, change string) error
}

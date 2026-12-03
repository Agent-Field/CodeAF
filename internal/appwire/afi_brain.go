package appwire

import (
	"context"
	"errors"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	afiwire "github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// THE AFI BRAIN'S APP METHODS (hello feature "afi.topics"). The UI says
// channel and thread; the brain (internal/afibrain/wire) says collection and
// case Topic. Every method runs in the person's own scope: the local engine
// hosts personal Afi only. A store refusal keeps its meaning on the wire:
// a missing row, or one in another scope, is not_found, and a write against
// an old revision is stale. An engine without a brain, or with one turned
// off, serves none of these and does not advertise the feature.

// afiBrainBackend is an engine that can host the brain. The brain is
// reported, not assumed: it is off when its factory is not wired, its store
// did not open, or the person turned it off.
type afiBrainBackend interface {
	AfiBrain() (afiwire.Brain, bool)
}

// Bounds on what the afi methods take.
const (
	afiIDMax       = 256
	afiNameMax     = 120
	afiHomePageMax = 200
	afiHomePage    = 50
	afiReadWithin  = 15 * time.Second
	// afiModelWithin bounds a call that may run a priced model (a draft, a
	// reply, a home message).
	afiModelWithin = 2 * time.Minute
)

func withAfiTopicsFeature(h Hello, e Engine) Hello {
	if b, ok := e.(afiBrainBackend); ok {
		if brain, on := b.AfiBrain(); on && brain != nil {
			return withFeature(h, afiwire.Feature)
		}
	}
	return h
}

// afiBrainOf is the engine's brain, or the refusal an old or off engine gets.
func afiBrainOf(e Engine, method string) (afiwire.Brain, error) {
	if b, ok := e.(afiBrainBackend); ok {
		if brain, on := b.AfiBrain(); on && brain != nil {
			return brain, nil
		}
	}
	return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", method)
}

// The afi brain's typed refusals. Each carries its account in Error.Detail,
// so the app reads it rather than the sentence.
const (
	// CodeNeedsApproval is a steer of an agent channel that would loosen its
	// job: it waits as a pending change. Detail is afiwire.ApprovalNeeded
	// {pendingId, why, proposed, change}; afi.channel.approve answers it.
	CodeNeedsApproval = "needs_approval"
	// CodeNameTaken is a channel name already in use. Detail is
	// afiwire.NameTaken {taken, suggestions}.
	CodeNameTaken = "name_taken"
)

// afiError is a brain refusal in the wire's words.
func afiError(err error) error {
	var wait afiwire.NeedsApprovalError
	var clash afiwire.NameTakenError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &wait):
		return &Error{Code: CodeNeedsApproval, Message: strings.TrimPrefix(err.Error(), "afibrain: "), Detail: wait.NeedsApproval(), cause: err}
	case errors.As(err, &clash):
		if n, ok := clash.NameTaken(); ok {
			if n.Suggestions == nil {
				n.Suggestions = []string{}
			}
			return &Error{Code: CodeNameTaken, Message: strings.TrimPrefix(err.Error(), "afibrain: "), Detail: n, cause: err}
		}
		return Errorf(CodeBadParams, "%s", strings.TrimPrefix(err.Error(), "afibrain: "))
	case errors.Is(err, store.ErrNotFound):
		return Errorf(CodeNotFound, "%s", strings.TrimPrefix(err.Error(), "afibrain: "))
	case errors.Is(err, store.ErrStale):
		return Errorf(CodeStale, "%s", strings.TrimPrefix(err.Error(), "afibrain: "))
	}
	return err
}

func afiID(field, id string) error {
	if strings.TrimSpace(id) == "" || len(id) > afiIDMax || strings.TrimSpace(id) != id || !noControl(id) || strings.ContainsAny(id, "\n\r\t") {
		return Errorf(CodeBadParams, "%s is required: at most %d bytes, no spaces around it", field, afiIDMax)
	}
	return nil
}

func afiText(field, text string, max int) error {
	if strings.TrimSpace(text) == "" || len(text) > max || !noControl(text) {
		return Errorf(CodeBadParams, "%s needs text of at most %d bytes", field, max)
	}
	return nil
}

func afiRev(rev int64) error {
	if rev <= 0 {
		return Errorf(CodeBadParams, "rev, the revision you read, is required")
	}
	return nil
}

// afiCall runs one brain call in the personal scope and maps its refusal.
func afiCall[P, R any](name string, within time.Duration, check func(P) error, run func(context.Context, afiwire.Brain, P) (*R, error)) method {
	return typed(func(e Engine, p P) (*R, error) {
		brain, err := afiBrainOf(e, name)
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
		out, err := run(ctx, brain, p)
		if err != nil {
			return nil, afiError(err)
		}
		return out, nil
	})
}

const personal = ab.ScopePersonal

// Params and answers the wire shapes do not already name.
type (
	// AfiEmpty is the params of a method that takes nothing.
	AfiEmpty struct{}
	// AfiIDParams names one channel, thread or remembered fact.
	AfiIDParams struct {
		ID string `json:"id"`
	}
	AfiDraftParams struct {
		Sentence string `json:"sentence"`
	}
	AfiCreateParams struct {
		Draft afiwire.Draft `json:"draft"`
	}
	AfiTextParams struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	AfiMemoryEditParams struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}

	AfiChannelAnswer struct {
		Channel afiwire.ChannelRow `json:"channel"`
	}
	AfiDraftAnswer struct {
		Draft afiwire.Draft `json:"draft"`
	}
	AfiCreateAnswer struct {
		Channel      afiwire.ChannelRow `json:"channel"`
		AutomationID string             `json:"automationId"`
	}
	AfiSteerAnswer struct {
		Channel afiwire.ChannelRow `json:"channel"`
		Change  string             `json:"change"`
	}
	AfiThreadsAnswer struct {
		Threads []afiwire.ThreadRow `json:"threads"`
	}
	AfiThreadAnswer struct {
		Thread afiwire.ThreadRow `json:"thread"`
	}
	AfiPostsAnswer struct {
		Posts []ab.Post `json:"posts"`
	}
	AfiHomeAnswer struct {
		Items []afiwire.HomeItem `json:"items"`
	}
	AfiFactAnswer struct {
		Fact store.MemoryFact `json:"fact"`
	}
)

var (
	afiChannelActs = map[string]bool{"rename": true, "mute": true, "unmute": true, "seen": true, "archive": true}
	afiThreadActs  = map[string]bool{"resolve": true, "dismiss": true, "move": true, "seen": true, "mute": true, "unmute": true}
)

func checkAfiChannelAct(p afiwire.ChannelActParams) error {
	if err := afiID("id", p.ID); err != nil {
		return err
	}
	if err := afiRev(p.Rev); err != nil {
		return err
	}
	if !afiChannelActs[p.Act] {
		return Errorf(CodeBadParams, "act is one of rename, mute, unmute, seen, archive")
	}
	if p.Act == "rename" {
		if err := afiText("name", p.Name, afiNameMax); err != nil {
			return err
		}
	}
	if p.Seq < 0 {
		return Errorf(CodeBadParams, "seq cannot be negative")
	}
	return nil
}

func checkAfiThreadAct(p afiwire.ThreadActParams) error {
	if err := afiID("id", p.ID); err != nil {
		return err
	}
	if err := afiRev(p.Rev); err != nil {
		return err
	}
	if !afiThreadActs[p.Act] {
		return Errorf(CodeBadParams, "act is one of resolve, dismiss, move, seen, mute, unmute")
	}
	if p.Act == "move" {
		if err := afiID("channel", p.Channel); err != nil {
			return err
		}
	}
	if p.Seq < 0 {
		return Errorf(CodeBadParams, "seq cannot be negative")
	}
	return nil
}

func checkAfiDraft(d afiwire.Draft) error {
	if err := afiText("draft.name", d.Name, afiNameMax); err != nil {
		return err
	}
	if err := afiText("draft.sentence", d.Sentence, ActionTextMax); err != nil {
		return err
	}
	if d.BudgetUSD < 0 || d.QuoteUSD < 0 {
		return Errorf(CodeBadParams, "a draft's budget and quote cannot be negative")
	}
	return nil
}

func checkAfiThreads(p afiwire.ThreadsListParams) error {
	if p.Channel != "" {
		if err := afiID("channel", p.Channel); err != nil {
			return err
		}
	}
	for _, s := range p.States {
		if err := afiID("states", s); err != nil {
			return err
		}
	}
	return nil
}

func checkAfiHomeItems(p afiwire.HomeItemsParams) error {
	if p.AfterSeq < 0 || p.BeforeSeq < 0 || p.Limit < 0 || p.Limit > afiHomePageMax {
		return Errorf(CodeBadParams, "afterSeq and beforeSeq cannot be negative, and limit is at most %d", afiHomePageMax)
	}
	return nil
}

func checkAfiID(p AfiIDParams) error { return afiID("id", p.ID) }

func init() {
	methods["afi.channels.list"] = afiCall("afi.channels.list", afiReadWithin, nil,
		func(ctx context.Context, b afiwire.Brain, p afiwire.ChannelsListParams) (*afiwire.ChannelsList, error) {
			out, err := b.Channels(ctx, personal, p)
			out.Channels = nonNil(out.Channels)
			return &out, err
		})
	methods["afi.channel.get"] = afiCall("afi.channel.get", afiReadWithin, checkAfiID,
		func(ctx context.Context, b afiwire.Brain, p AfiIDParams) (*afiwire.ChannelView, error) {
			out, err := b.Channel(ctx, personal, p.ID)
			out.Threads = nonNil(out.Threads)
			return &out, err
		})
	methods["afi.channel.act"] = afiCall("afi.channel.act", afiReadWithin, checkAfiChannelAct,
		func(ctx context.Context, b afiwire.Brain, p afiwire.ChannelActParams) (*AfiChannelAnswer, error) {
			row, err := b.ChannelAct(ctx, personal, p)
			return &AfiChannelAnswer{Channel: row}, err
		})
	methods["afi.channel.draft"] = afiCall("afi.channel.draft", afiModelWithin,
		func(p AfiDraftParams) error { return afiText("sentence", p.Sentence, ActionTextMax) },
		func(ctx context.Context, b afiwire.Brain, p AfiDraftParams) (*AfiDraftAnswer, error) {
			d, err := b.ChannelDraft(ctx, personal, p.Sentence)
			return &AfiDraftAnswer{Draft: d}, err
		})
	methods["afi.channel.create"] = afiCall("afi.channel.create", afiReadWithin,
		func(p AfiCreateParams) error { return checkAfiDraft(p.Draft) },
		func(ctx context.Context, b afiwire.Brain, p AfiCreateParams) (*AfiCreateAnswer, error) {
			row, automation, err := b.ChannelCreate(ctx, personal, p.Draft)
			return &AfiCreateAnswer{Channel: row, AutomationID: automation}, err
		})
	methods["afi.channel.steer"] = afiCall("afi.channel.steer", afiModelWithin,
		func(p AfiTextParams) error {
			if err := afiID("id", p.ID); err != nil {
				return err
			}
			return afiText("text", p.Text, ActionTextMax)
		},
		func(ctx context.Context, b afiwire.Brain, p AfiTextParams) (*AfiSteerAnswer, error) {
			row, change, err := b.ChannelSteer(ctx, personal, p.ID, p.Text)
			return &AfiSteerAnswer{Channel: row, Change: change}, err
		})
	methods["afi.channel.approve"] = afiCall("afi.channel.approve", afiReadWithin,
		func(p afiwire.ChannelApproveParams) error {
			if err := afiID("id", p.ID); err != nil {
				return err
			}
			return afiID("pendingId", p.PendingID)
		},
		func(ctx context.Context, b afiwire.Brain, p afiwire.ChannelApproveParams) (*AfiSteerAnswer, error) {
			row, change, err := b.ChannelApprove(ctx, personal, p)
			return &AfiSteerAnswer{Channel: row, Change: change}, err
		})
	methods["afi.threads.list"] = afiCall("afi.threads.list", afiReadWithin, checkAfiThreads,
		func(ctx context.Context, b afiwire.Brain, p afiwire.ThreadsListParams) (*AfiThreadsAnswer, error) {
			rows, err := b.Threads(ctx, personal, p)
			return &AfiThreadsAnswer{Threads: nonNil(rows)}, err
		})
	methods["afi.thread.get"] = afiCall("afi.thread.get", afiReadWithin, checkAfiID,
		func(ctx context.Context, b afiwire.Brain, p AfiIDParams) (*afiwire.ThreadView, error) {
			out, err := b.Thread(ctx, personal, p.ID)
			return &out, err
		})
	methods["afi.thread.act"] = afiCall("afi.thread.act", afiReadWithin, checkAfiThreadAct,
		func(ctx context.Context, b afiwire.Brain, p afiwire.ThreadActParams) (*AfiThreadAnswer, error) {
			row, err := b.ThreadAct(ctx, personal, p)
			return &AfiThreadAnswer{Thread: row}, err
		})
	methods["afi.thread.reply"] = afiCall("afi.thread.reply", afiModelWithin,
		func(p AfiTextParams) error {
			if err := afiID("id", p.ID); err != nil {
				return err
			}
			return afiText("text", p.Text, ActionTextMax)
		},
		func(ctx context.Context, b afiwire.Brain, p AfiTextParams) (*AfiPostsAnswer, error) {
			posts, err := b.ThreadReply(ctx, personal, p.ID, p.Text)
			return &AfiPostsAnswer{Posts: nonNil(posts)}, err
		})
	methods["afi.ask.answer"] = afiCall("afi.ask.answer", afiReadWithin,
		func(p afiwire.AskAnswerParams) error {
			if err := afiID("askId", p.AskID); err != nil {
				return err
			}
			return afiText("answer", p.Answer, ActionTextMax)
		},
		func(ctx context.Context, b afiwire.Brain, p afiwire.AskAnswerParams) (*afiwire.AskAnswered, error) {
			out, err := b.AskAnswer(ctx, personal, p)
			return &out, err
		})
	methods["afi.home.items"] = afiCall("afi.home.items", afiReadWithin, checkAfiHomeItems,
		func(ctx context.Context, b afiwire.Brain, p afiwire.HomeItemsParams) (*afiwire.HomePage, error) {
			if p.Limit == 0 {
				p.Limit = afiHomePage
			}
			out, err := b.HomeItems(ctx, personal, p)
			out.Items = nonNil(out.Items)
			if out.Rows == nil {
				out.Rows = map[string]afiwire.ThreadRow{}
			}
			return &out, err
		})
	methods["afi.home.send"] = afiCall("afi.home.send", afiModelWithin,
		func(p afiwire.HomeSendParams) error {
			if p.QuotedThreadID != "" {
				if err := afiID("quotedThreadId", p.QuotedThreadID); err != nil {
					return err
				}
			}
			return afiText("text", p.Text, ActionTextMax)
		},
		func(ctx context.Context, b afiwire.Brain, p afiwire.HomeSendParams) (*AfiHomeAnswer, error) {
			items, err := b.HomeSend(ctx, personal, p)
			return &AfiHomeAnswer{Items: nonNil(items)}, err
		})
	methods["afi.home.whats_new"] = afiCall("afi.home.whats_new", afiModelWithin, nil,
		func(ctx context.Context, b afiwire.Brain, _ AfiEmpty) (*AfiHomeAnswer, error) {
			items, err := b.WhatsNew(ctx, personal)
			return &AfiHomeAnswer{Items: nonNil(items)}, err
		})
	methods["afi.today.threads"] = afiCall("afi.today.threads", afiReadWithin, nil,
		func(ctx context.Context, b afiwire.Brain, _ AfiEmpty) (*afiwire.Today, error) {
			out, err := b.Today(ctx, personal)
			out.NeedsYou, out.Moving, out.StillOpen = nonNil(out.NeedsYou), nonNil(out.Moving), nonNil(out.StillOpen)
			return &out, err
		})
	methods["afi.brain.memory.list"] = afiCall("afi.brain.memory.list", afiReadWithin, nil,
		func(ctx context.Context, b afiwire.Brain, _ AfiEmpty) (*memory.MemoryView, error) {
			out, err := b.Memory(ctx, personal)
			return &out, err
		})
	methods["afi.brain.memory.edit"] = afiCall("afi.brain.memory.edit", afiReadWithin,
		func(p AfiMemoryEditParams) error {
			if err := afiID("id", p.ID); err != nil {
				return err
			}
			return afiText("value", p.Value, ActionTextMax)
		},
		func(ctx context.Context, b afiwire.Brain, p AfiMemoryEditParams) (*AfiFactAnswer, error) {
			fact, err := b.MemoryEdit(ctx, personal, p.ID, p.Value)
			return &AfiFactAnswer{Fact: fact}, err
		})
	methods["afi.brain.memory.forget"] = afiCall("afi.brain.memory.forget", afiReadWithin, checkAfiID,
		func(ctx context.Context, b afiwire.Brain, p AfiIDParams) (*Empty, error) {
			return done(b.MemoryForget(ctx, personal, p.ID))
		})
	methods["afi.brain.status"] = afiCall("afi.brain.status", afiReadWithin, nil,
		func(ctx context.Context, b afiwire.Brain, _ AfiEmpty) (*afiwire.Status, error) {
			out, err := b.Status(ctx, personal)
			return &out, err
		})
}

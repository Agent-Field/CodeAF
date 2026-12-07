// Package wire holds the shapes and seams of the Afi brain's app methods
// (hello feature "afi.topics"). The UI says channel and thread; the engine
// says collection and case Topic. Every shape here is what the desk reads.
//
// Three implementations meet at these interfaces:
//   - Brain (internal/afibrain/brain) answers every read and act;
//   - AgentJobs (internal/afibrain/agentjob) drafts, creates and steers agent
//     channels on real Automations;
//   - Runner (internal/afibrain/run) turns signals into threads on the clock
//     and runs the first-connect backfill.
//
// The host (cmd/codeaf appBackend) owns all three and appwire calls Brain.
package wire

import (
	"context"
	"encoding/json"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// Feature is the hello feature word that turns the desk's brain UI on.
const Feature = "afi.topics"

// Dots and desk groups, mirrored from package home.
const (
	DotRed  = "red"
	DotGold = "gold"
	DotBlue = "blue"
	DotGray = "gray"

	GroupNeedsYou = "needs_you"
	GroupRunning  = "running"
	GroupWaiting  = "waiting"
	GroupDone     = "done"
)

// Ref names a row by id and name.
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Deadline is a thread's deadline with its spoken label ("by 4:20 pm").
type Deadline struct {
	At    time.Time `json:"at"`
	Label string    `json:"label"`
}

// ChannelRow is one channel in the sidebar or toggle list.
type ChannelRow struct {
	ID         string     `json:"id"`
	Rev        int64      `json:"rev"`
	Name       string     `json:"name"`
	Origin     string     `json:"origin"` // auto | agent
	Unread     bool       `json:"unread"`
	NeedsYou   int        `json:"needsYou"`
	Muted      bool       `json:"muted"`
	Quiet      bool       `json:"quiet"`
	LastPostAt *time.Time `json:"lastPostAt,omitempty"`
	Threads    int        `json:"threads"`
}

// ThreadRow is one thread row: home chat, channel page, Today and the desk.
type ThreadRow struct {
	ID        string       `json:"id"`
	Rev       int64        `json:"rev"`
	Title     string       `json:"title"`
	Channel   *Ref         `json:"channel,omitempty"`
	Kind      ab.Kind      `json:"kind"`
	State     string       `json:"state"`
	Dot       string       `json:"dot"`       // red | gold | blue | gray
	Working   bool         `json:"working"`   // the gold/blue dot pulses
	DeskGroup string       `json:"deskGroup"` // needs_you | running | waiting | done
	DotWord   string       `json:"dotWord"`
	Fact      []ab.Segment `json:"fact"`
	Deadline  *Deadline    `json:"deadline,omitempty"`
	Replies   int          `json:"replies"`
	ChangedAt time.Time    `json:"changedAt"`
	Unread    bool         `json:"unread"`
}

// HomeItem is one entry in the persistent home chat.
type HomeItem struct {
	Seq      int64     `json:"seq"`
	At       time.Time `json:"at"`
	Type     string    `json:"type"`   // message | thread_row | stub | rundown
	Author   string    `json:"author"` // me | afi
	Text     string    `json:"text,omitempty"`
	LeadIn   string    `json:"leadIn,omitempty"`
	ThreadID string    `json:"threadId,omitempty"`
	Group    string    `json:"group,omitempty"` // needs_you | moving | fyi
}

// Home item types.
const (
	HomeMessage   = "message"
	HomeThreadRow = "thread_row"
	HomeStub      = "stub"
	HomeRundown   = "rundown"
)

// AgentHeader is the agent channel's header: Job · Sources · Next run · Trust · Spend.
type AgentHeader struct {
	Job           string     `json:"job"`
	Summary       string     `json:"summary"`
	Sources       []string   `json:"sources"`
	Missing       []string   `json:"missing"`
	NextRunAt     *time.Time `json:"nextRunAt,omitempty"`
	Trust         string     `json:"trust"` // asks_first | earning | trusted
	Approved      int        `json:"approved"`
	SpendMonthUSD float64    `json:"spendMonthUSD"`
	BudgetUSD     float64    `json:"budgetUSD"`
}

// Draft is a proposed agent channel: an AgentJob plus its name and quote.
type Draft struct {
	ab.AgentJob
	Name     string  `json:"name"`
	QuoteUSD float64 `json:"quoteUsd"` // what drafting cost, already spent
}

// SlotView is one slot of a typed thread body; Was lists superseded values,
// oldest first, for the history fold only.
type SlotView struct {
	Value string   `json:"value"`
	Was   []string `json:"was,omitempty"`
}

// Body is the typed body of a thread.
type Body struct {
	Kind  ab.Kind             `json:"kind"`
	Slots map[string]SlotView `json:"slots"`
}

// Now is a thread's Now line.
type Now struct {
	Status []ab.Segment `json:"status"`
	Next   ab.Next      `json:"next"`
}

// ThreadView is afi.thread.get.
type ThreadView struct {
	Thread  ab.Topic    `json:"thread"`
	Row     ThreadRow   `json:"row"`
	Now     Now         `json:"now"`
	Posts   []ab.Post   `json:"posts"`
	Asks    []store.Ask `json:"asks"`
	History []ab.Fact   `json:"history"`
	Body    Body        `json:"body"`
}

// ChannelsList is afi.channels.list.
type ChannelsList struct {
	Channels  []ChannelRow `json:"channels"`
	Quiet     int          `json:"quiet"`
	Archived  int          `json:"archived"`
	EmptyLine string       `json:"emptyLine,omitempty"`
}

// ChannelView is afi.channel.get.
type ChannelView struct {
	Channel ChannelRow   `json:"channel"`
	Agent   *AgentHeader `json:"agent,omitempty"`
	Threads []ThreadRow  `json:"threads"`
	Folded  int          `json:"folded"`
}

// HomePage is afi.home.items.
type HomePage struct {
	ChatID   string               `json:"chatId"`
	Items    []HomeItem           `json:"items"`
	Rows     map[string]ThreadRow `json:"rows"`
	NeedsYou int                  `json:"needsYou"`
}

// Today is afi.today.threads.
type Today struct {
	NeedsYou    []ThreadRow `json:"needsYou"`
	Moving      []ThreadRow `json:"moving"`
	Fyi         int         `json:"fyi"`
	StillOpen   []ThreadRow `json:"stillOpen"`
	FoldedToday int         `json:"foldedToday"`
}

// Backfill reports first-connect progress.
type Backfill struct {
	Source      string  `json:"source"`
	DaysCovered int     `json:"daysCovered"`
	Signals     int     `json:"signals"`
	SpendUSD    float64 `json:"spendUsd"`
	Done        bool    `json:"done"`
}

// Status is afi.brain.status.
type Status struct {
	Model         string    `json:"model"`
	Idle          string    `json:"idle,omitempty"`
	SpendTodayUSD float64   `json:"spendTodayUSD"`
	CapUSD        float64   `json:"capUSD"`
	PingsToday    int       `json:"pingsToday"`
	Backfill      *Backfill `json:"backfill,omitempty"`
	// ReplayAt is the replay's virtual time (CODEAF_AFI_REPLAY); absent live.
	ReplayAt *time.Time `json:"replayAt,omitempty"`
	// Setup is each setup step still missing, in the order to ask them; sent
	// only in shadow mode, and absent once nothing is missing (setup.go).
	Setup []SetupStep `json:"setup,omitempty"`
}

// Params of the acts.
type (
	ChannelsListParams struct {
		UnreadOnly bool `json:"unreadOnly,omitempty"`
	}
	ChannelActParams struct {
		ID   string `json:"id"`
		Rev  int64  `json:"rev"`
		Act  string `json:"act"` // rename | mute | unmute | seen | archive
		Name string `json:"name,omitempty"`
		Seq  int64  `json:"seq,omitempty"`
	}
	ThreadsListParams struct {
		Channel     string   `json:"channel,omitempty"`
		States      []string `json:"states,omitempty"`
		IncludeDone bool     `json:"includeDone,omitempty"`
	}
	ThreadActParams struct {
		ID      string `json:"id"`
		Rev     int64  `json:"rev"`
		Act     string `json:"act"` // resolve | dismiss | move | seen | mute | unmute
		Channel string `json:"channel,omitempty"`
		Seq     int64  `json:"seq,omitempty"`
	}
	ChannelApproveParams struct {
		ID        string `json:"id"`
		PendingID string `json:"pendingId"`
		Approve   bool   `json:"approve"`
	}
	AskAnswerParams struct {
		AskID  string `json:"askId"`
		Answer string `json:"answer"`
		Always bool   `json:"always,omitempty"`
	}
	HomeItemsParams struct {
		AfterSeq  int64 `json:"afterSeq,omitempty"`
		BeforeSeq int64 `json:"beforeSeq,omitempty"`
		Limit     int   `json:"limit,omitempty"`
	}
	HomeSendParams struct {
		Text           string `json:"text"`
		QuotedThreadID string `json:"quotedThreadId,omitempty"`
	}
)

// AskAnswered is afi.ask.answer's result.
type AskAnswered struct {
	Thread  ThreadRow   `json:"thread"`
	Receipt *ab.Receipt `json:"receipt,omitempty"`
}

// Brain answers every afi.* app method. Scope is always the caller's.
// Errors: store.ErrNotFound (unknown or other scope), store.ErrStale (rev).
type Brain interface {
	Channels(ctx context.Context, scope ab.Scope, p ChannelsListParams) (ChannelsList, error)
	Channel(ctx context.Context, scope ab.Scope, id string) (ChannelView, error)
	ChannelAct(ctx context.Context, scope ab.Scope, p ChannelActParams) (ChannelRow, error)
	ChannelDraft(ctx context.Context, scope ab.Scope, sentence string) (Draft, error)
	ChannelCreate(ctx context.Context, scope ab.Scope, d Draft) (ChannelRow, string, error)
	ChannelSteer(ctx context.Context, scope ab.Scope, id, text string) (ChannelRow, string, error)
	// ChannelApprove answers a steer that waits for the person (a
	// NeedsApprovalError): yes applies it and answers the change line, no
	// settles it and answers "".
	ChannelApprove(ctx context.Context, scope ab.Scope, p ChannelApproveParams) (ChannelRow, string, error)

	Threads(ctx context.Context, scope ab.Scope, p ThreadsListParams) ([]ThreadRow, error)
	Thread(ctx context.Context, scope ab.Scope, id string) (ThreadView, error)
	ThreadAct(ctx context.Context, scope ab.Scope, p ThreadActParams) (ThreadRow, error)
	ThreadReply(ctx context.Context, scope ab.Scope, id, text string) ([]ab.Post, error)
	AskAnswer(ctx context.Context, scope ab.Scope, p AskAnswerParams) (AskAnswered, error)

	HomeItems(ctx context.Context, scope ab.Scope, p HomeItemsParams) (HomePage, error)
	HomeSend(ctx context.Context, scope ab.Scope, p HomeSendParams) ([]HomeItem, error)
	WhatsNew(ctx context.Context, scope ab.Scope) ([]HomeItem, error)
	Today(ctx context.Context, scope ab.Scope) (Today, error)

	Memory(ctx context.Context, scope ab.Scope) (memory.MemoryView, error)
	MemoryEdit(ctx context.Context, scope ab.Scope, id, value string) (store.MemoryFact, error)
	MemoryForget(ctx context.Context, scope ab.Scope, id string) error
	Status(ctx context.Context, scope ab.Scope) (Status, error)
}

// AgentJobs drafts, creates and steers agent channels. Brain delegates the
// three channel calls to it. Each run of the Automation produces threads in
// its channel through Runner.
type AgentJobs interface {
	Draft(ctx context.Context, scope ab.Scope, sentence string) (Draft, error)
	// Create makes the collection Topic (Origin agent) and a real Automation,
	// returning the channel id and automation id.
	Create(ctx context.Context, scope ab.Scope, d Draft) (channelID, automationID string, err error)
	// Steer applies a message to the Automation, posts the change line in the
	// channel, and returns that line. Callers never post it again.
	Steer(ctx context.Context, scope ab.Scope, channelID, text string) (change string, err error)
	// Approve answers a pending change a steer left (approve false is "not
	// now"): yes applies it, posts the change and answers its line.
	Approve(ctx context.Context, scope ab.Scope, channelID, pendingID string, approve bool) (change string, err error)
	// Header reads the agent header for a channel.
	Header(ctx context.Context, scope ab.Scope, channelID string) (*AgentHeader, error)
}

// ApprovalNeeded is the typed account of a steer that waits for the
// person's yes: the pending change to answer with afi.channel.approve, why it
// waits, the whole job it proposes, and the question to ask.
type ApprovalNeeded struct {
	PendingID string      `json:"pendingId"`
	Why       string      `json:"why"`
	Proposed  ab.AgentJob `json:"proposed"`
	Change    string      `json:"change"`
}

// NeedsApprovalError is a refusal that waits for the person's yes.
type NeedsApprovalError interface {
	error
	NeedsApproval() ApprovalNeeded
}

// NameTaken is the typed account of a channel name already in use, with free
// one-word names to offer instead.
type NameTaken struct {
	Taken       string   `json:"taken"`
	Suggestions []string `json:"suggestions"`
}

// NameTakenError is a refusal of a channel name; ok is false when the name
// is refused for its shape rather than taken.
type NameTakenError interface {
	error
	NameTaken() (NameTaken, bool)
}

// Completer is the brain's model seam for replies, drafting and rundowns.
// It is priced and reserved before it runs; Key is for cassettes only.
type Completer interface {
	Text(ctx context.Context, req TextRequest) (text string, costUSD float64, err error)
}

// TextRequest is one quoted model call.
type TextRequest struct {
	Key       string          `json:"key"`
	System    string          `json:"system"`
	User      string          `json:"user"`
	Schema    json.RawMessage `json:"schema,omitempty"`
	MaxTokens int             `json:"maxTokens"`
}

// Runner turns signals into threads.
type Runner interface {
	// Step polls every source once, ingests, triages within budget, applies
	// topics, places channels, proposes earned channels, sweeps, and writes
	// home items. It is safe to call on every clock tick.
	Step(ctx context.Context, scope ab.Scope, now time.Time) (StepResult, error)
	// Backfill runs first-connect over days of history once.
	Backfill(ctx context.Context, scope ab.Scope, source string, days int, now time.Time) (Backfill, error)
}

// StepResult counts one Step for logs and the replay gate.
type StepResult struct {
	Signals   int     `json:"signals"`
	Dropped   int     `json:"dropped"`
	Triaged   int     `json:"triaged"`
	Created   int     `json:"created"`
	Updated   int     `json:"updated"`
	HomeItems int     `json:"homeItems"`
	Pings     int     `json:"pings"`
	SpendUSD  float64 `json:"spendUsd"`
}

// HomeWriter appends to the home chat. Brain implements it (it owns the
// home_items and live_cards tables); Runner calls it when a change enters.
// PostThreadRow re-anchors: an earlier live row for the thread becomes a stub.
type HomeWriter interface {
	PostThreadRow(ctx context.Context, scope ab.Scope, threadID, leadIn, group string, at time.Time) (HomeItem, error)
}

// Meter reports spend, pings and backfill progress. Runner implements it
// (it owns the budget table and the backfills table); Brain's Status reads it.
type Meter interface {
	SpentToday(ctx context.Context, scope ab.Scope, now time.Time) (float64, error)
	CapUSD() float64
	PingsToday(ctx context.Context, scope ab.Scope, now time.Time) (int, error)
	LastBackfill(ctx context.Context, scope ab.Scope) (*Backfill, error)
}

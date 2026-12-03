package brain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/voice"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Reply context sizes.
const (
	PackPosts  = 6
	PackMemory = 6
	replyMax   = 400 // tokens
)

// Lines Afi says when it can't compose an answer.
const (
	UnavailableLine = "Afi can't answer right now. The thread has the latest."
	generalFallback = "Afi can't answer that well right now."
)

const systemThread = `You are Afi, a personal assistant. Answer the person's message about one thread in plain conversational text, at most 120 words, conclusion first.
Use only the current facts, open asks, recent posts and memory given. Values listed under "Was" are superseded: they are no longer true, so never state or repeat them.
If something is not in the context, say it is unverified instead of guessing.`

const systemGeneral = `You are Afi, a personal assistant. Answer the person's message in plain conversational text, at most 120 words, conclusion first.
Use only what you are given about them. If something is not known, say so instead of guessing.`

// SlotValue is one current fact of a thread.
type SlotValue struct {
	Slot  string `json:"slot"`
	Value string `json:"value"`
}

// ContextPack is what one reply turn sees: the thread's current truth, its
// open Asks, the last posts and current semantic memory. Superseded values
// sit only under Was, marked old; they never read as current.
type ContextPack struct {
	ThreadID string              `json:"threadId,omitempty"`
	Title    string              `json:"title,omitempty"`
	Kind     ab.Kind             `json:"kind,omitempty"`
	State    ab.TopicState       `json:"state,omitempty"`
	Status   string              `json:"status,omitempty"`
	Next     ab.Next             `json:"next"`
	Deadline *time.Time          `json:"deadline,omitempty"`
	Facts    []SlotValue         `json:"facts,omitempty"`
	Was      map[string][]string `json:"was,omitempty"`
	Asks     []string            `json:"asks,omitempty"`
	Posts    []string            `json:"posts,omitempty"`
	Memory   []string            `json:"memory,omitempty"`
}

// Superseded lists every value under Was: the reply lint refuses them.
func (p ContextPack) Superseded() []string {
	var out []string
	for _, vs := range p.Was {
		out = append(out, vs...)
	}
	return out
}

// Prompt renders the pack and the person's message as the user turn.
func (p ContextPack) Prompt(message string) string {
	var b strings.Builder
	if p.ThreadID != "" {
		fmt.Fprintf(&b, "Thread: %s (%s, %s)\n", p.Title, p.Kind, p.State)
		if p.Status != "" {
			fmt.Fprintf(&b, "Now: %s\n", p.Status)
		}
		if p.Next.Step != "" {
			fmt.Fprintf(&b, "Next: %s", p.Next.Step)
			if p.Next.Owner != "" {
				fmt.Fprintf(&b, " (owner %s)", p.Next.Owner)
			}
			if p.Next.DueAt != nil {
				fmt.Fprintf(&b, " due %s", p.Next.DueAt.Format(time.RFC3339))
			}
			b.WriteString("\n")
		}
		if p.Deadline != nil {
			fmt.Fprintf(&b, "Deadline: %s\n", p.Deadline.Format(time.RFC3339))
		}
		b.WriteString("Current facts:\n")
		for _, f := range p.Facts {
			fmt.Fprintf(&b, "- %s: %s\n", f.Slot, f.Value)
		}
		if len(p.Was) > 0 {
			b.WriteString("Was (superseded, no longer true; never repeat):\n")
			for _, f := range p.Facts {
				if vs := p.Was[f.Slot]; len(vs) > 0 {
					fmt.Fprintf(&b, "- %s: %s\n", f.Slot, strings.Join(vs, ", "))
				}
			}
		}
		if len(p.Asks) > 0 {
			b.WriteString("Open asks:\n")
			for _, a := range p.Asks {
				fmt.Fprintf(&b, "- %s\n", a)
			}
		}
		if len(p.Posts) > 0 {
			b.WriteString("Recent posts:\n")
			for _, s := range p.Posts {
				fmt.Fprintf(&b, "- %s\n", s)
			}
		}
	}
	if len(p.Memory) > 0 {
		b.WriteString("What Afi remembers:\n")
		for _, m := range p.Memory {
			fmt.Fprintf(&b, "- %s\n", m)
		}
	}
	fmt.Fprintf(&b, "Message: %s\n", message)
	return b.String()
}

// memoryLines retrieves current semantic memory for the message.
func (b *Brain) memoryLines(ctx context.Context, scope ab.Scope, entities []string, text string) ([]string, error) {
	got, err := memory.Retrieve(ctx, b.st, scope, memory.Query{Entities: entities, Text: text, K: PackMemory}, b.now())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range got {
		f := s.Fact
		out = append(out, strings.TrimSpace(strings.Join([]string{f.Subject, f.Predicate, f.Value}, " ")))
	}
	return out, nil
}

// threadPack builds the ContextPack for a reply on t.
func (b *Brain) threadPack(ctx context.Context, scope ab.Scope, t ab.Topic, message string) (ContextPack, error) {
	p := ContextPack{ThreadID: t.ID, Title: t.Title, Kind: t.Kind, State: t.State, Status: ab.Plain(store.ComposeStatus(t)),
		Next: t.Next, Deadline: t.DeadlineAt}
	hist, err := b.st.FactHistory(ctx, scope, t.ID)
	if err != nil {
		return p, err
	}
	stale := map[string]bool{}
	for _, v := range supersededValues(hist) {
		stale[v] = true
	}
	for _, f := range hist {
		switch {
		case f.Current():
			p.Facts = append(p.Facts, SlotValue{Slot: f.Slot, Value: f.Value})
		case stale[f.Value]:
			if p.Was == nil {
				p.Was = map[string][]string{}
			}
			p.Was[f.Slot] = append(p.Was[f.Slot], f.Value)
		}
	}
	asks, err := b.st.AsksOf(ctx, scope, t.ID)
	if err != nil {
		return p, err
	}
	for _, a := range asks {
		if a.Open() {
			p.Asks = append(p.Asks, a.Question)
		}
	}
	posts, err := b.st.Posts(ctx, scope, t.ID, 0, 0)
	if err != nil {
		return p, err
	}
	if len(posts) > PackPosts {
		posts = posts[len(posts)-PackPosts:]
	}
	for _, post := range posts {
		p.Posts = append(p.Posts, post.Author+": "+postLine(post.Item))
	}
	p.Memory, err = b.memoryLines(ctx, scope, []string{t.Title}, message)
	return p, err
}

// postLine is one post as the prompt sees it. A delta names only its new
// value, so no superseded value reads as current.
func postLine(it ab.Item) string {
	if it.Kind == ab.ItemDelta && it.To != "" {
		return "changed " + strings.ReplaceAll(it.Slot, "_", " ") + " to " + it.To
	}
	return ab.Plain(it.Head)
}

// threadFallback is the plain line from current facts used when the model's
// answer fails the reply lint twice: "Boston trip: needs you. Now: …".
func threadFallback(t ab.Topic, superseded []string) string {
	head := ab.Plain(voice.Fallback(t).Head)
	line := head
	if s := ab.Plain(store.ComposeStatus(t)); s != "" {
		line += ". Now: " + s
	}
	if s := strings.TrimSpace(t.Next.Step); s != "" {
		line += ". Next: " + s
	}
	line += "."
	if len(voice.LintReply(line, superseded, false)) == 0 {
		return line
	}
	if line = head + "."; len(voice.LintReply(line, superseded, false)) == 0 {
		return line
	}
	return UnavailableLine
}

// complete asks the Completer once, and once more naming the broken rule
// when the answer fails voice.LintReply; a second failure (or a model
// error) gives the fallback line. Spend is the Completer's: it is quoted
// and reserved before it runs.
func (b *Brain) complete(ctx context.Context, key, system, user string, superseded []string, fallback string) string {
	if b.comp == nil {
		return UnavailableLine
	}
	req := wire.TextRequest{Key: key, System: system, User: user, MaxTokens: replyMax}
	for attempt := 0; attempt < 2; attempt++ {
		text, _, err := b.comp.Text(ctx, req)
		if err != nil {
			return fallback
		}
		text = strings.TrimSpace(text)
		vs := voice.LintReply(text, superseded, false)
		if text != "" && len(vs) == 0 {
			return text
		}
		why := "the answer was empty"
		if len(vs) > 0 {
			parts := make([]string, len(vs))
			for i, v := range vs {
				parts[i] = v.String()
			}
			why = strings.Join(parts, "; ")
		}
		req.User = user + "\nYour last answer broke a rule (" + why + "). Answer again without breaking it.\n"
	}
	return fallback
}

func cassetteKey(kind, id, user string) string {
	h := sha256.Sum256([]byte(user))
	return kind + "/" + id + "/" + hex.EncodeToString(h[:6])
}

// answerThread composes Afi's answer to message on thread t.
func (b *Brain) answerThread(ctx context.Context, scope ab.Scope, t ab.Topic, message string) (string, error) {
	if b.comp == nil {
		return UnavailableLine, nil
	}
	p, err := b.threadPack(ctx, scope, t, message)
	if err != nil {
		return "", err
	}
	sup := p.Superseded()
	user := p.Prompt(message)
	return b.complete(ctx, cassetteKey("reply", t.ID, user), systemThread, user, sup, threadFallback(t, sup)), nil
}

// answerGeneral composes Afi's answer in the home chat with memory only.
func (b *Brain) answerGeneral(ctx context.Context, scope ab.Scope, message string) (string, error) {
	if b.comp == nil {
		return UnavailableLine, nil
	}
	mem, err := b.memoryLines(ctx, scope, nil, message)
	if err != nil {
		return "", err
	}
	user := ContextPack{Memory: mem}.Prompt(message)
	return b.complete(ctx, cassetteKey("home", string(scope), user), systemGeneral, user, nil, generalFallback), nil
}

// messagePost is one plain conversation post on a thread.
func messagePost(topicID, author, text string) ab.Post {
	return ab.Post{TopicID: topicID, Author: author, Kind: ab.PostMessage,
		Item: ab.Item{TopicID: topicID, Kind: ab.PostMessage, Head: []ab.Segment{ab.T(text)}}}
}

// ThreadReply is afi.thread.reply: the person's post, then Afi's answer
// from the thread's ContextPack, both written to the thread's posts.
func (b *Brain) ThreadReply(ctx context.Context, scope ab.Scope, id, text string) ([]ab.Post, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("afibrain: a reply is empty")
	}
	t, err := b.thread(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	mine, err := b.st.AppendPost(ctx, scope, messagePost(t.ID, ab.AuthorMe, text))
	if err != nil {
		return nil, err
	}
	answer, err := b.answerThread(ctx, scope, t, text)
	if err != nil {
		return nil, err
	}
	afi, err := b.st.AppendPost(ctx, scope, messagePost(t.ID, ab.AuthorAfi, answer))
	if err != nil {
		return nil, err
	}
	return []ab.Post{mine, afi}, nil
}

package agentjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/topics"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// Run output limits: what one run may write. A run's words are data from a
// model; they are clipped, never followed.
const (
	maxRunItems   = 25
	maxTitleRunes = 80
	maxTextRunes  = 400
)

// RunItem is one thing a run found.
type RunItem struct {
	// Key is the item's stable key; the same key on a later run is the same
	// thread.
	Key   string  `json:"key"`
	Title string  `json:"title"`
	Kind  ab.Kind `json:"kind,omitempty"`
	// Facts are slot values; a slot the kind does not have is dropped.
	Facts   map[string]string `json:"facts,omitempty"`
	Summary string            `json:"summary,omitempty"`
}

// RunOutput is what one run of an agent's Automation produced.
type RunOutput struct {
	At     time.Time `json:"at,omitzero"`
	Items  []RunItem `json:"items"`
	Digest bool      `json:"digest"`
}

// RecordRun writes a run's output into its channel as threads, each placed
// in the channel and dated at the run: one digest thread for the run, or one
// thread per item. It answers the thread ids.
func (j *Jobs) RecordRun(ctx context.Context, scope ab.Scope, channelID string, run RunOutput) ([]string, error) {
	ch, job, err := j.channel(ctx, scope, channelID)
	if err != nil {
		return nil, err
	}
	if run.At.IsZero() {
		run.At = j.d.Now()
	}
	items := run.Items
	if len(items) > maxRunItems {
		items = items[:maxRunItems]
	}
	if len(items) == 0 {
		return nil, nil
	}
	svc := topics.New(j.d.Store)
	base := KeyOf(job.AutomationID)
	if run.Digest {
		id, err := j.digest(ctx, svc, scope, ch, base, run.At, items)
		if err != nil {
			return nil, err
		}
		return []string{id}, nil
	}
	var ids []string
	for _, it := range items {
		id, err := j.item(ctx, svc, scope, ch, base, run.At, it)
		if err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// item writes one item as its own thread.
func (j *Jobs) item(ctx context.Context, svc *topics.Service, scope ab.Scope, ch ab.Topic, base string, at time.Time, it RunItem) (string, error) {
	title := clip(oneLine(it.Title), maxTitleRunes)
	summary := clip(oneLine(it.Summary), maxTextRunes)
	if title == "" {
		title = clip(summary, maxTitleRunes)
	}
	if title == "" {
		return "", fmt.Errorf("afibrain: a run item needs a title")
	}
	key := clip(oneLine(it.Key), maxTitleRunes)
	if key == "" {
		key = strings.ToLower(title)
	}
	kind := it.Kind
	if !ab.Default.Known(kind) {
		kind = ab.KindGeneric
	}
	spec := ab.Default.Kind(kind)
	var facts []store.FactInput
	slots := make([]string, 0, len(it.Facts))
	for s := range it.Facts {
		slots = append(slots, s)
	}
	sort.Strings(slots)
	has := map[string]bool{}
	for _, s := range slots {
		v := clip(oneLine(it.Facts[s]), maxTextRunes)
		if v == "" || !spec.HasSlot(s) {
			continue
		}
		facts = append(facts, store.FactInput{Slot: s, Value: v})
		has[s] = true
	}
	if summary != "" && spec.HasSlot("status") && !has["status"] {
		facts = append(facts, store.FactInput{Slot: "status", Value: summary})
	}
	applied, err := svc.Apply(ctx, scope, topics.Update{Key: base + ":item:" + key, Title: title, Kind: kind,
		Channel: ch.ID, Facts: facts, At: at})
	if err != nil {
		return "", err
	}
	head := summary
	if head == "" {
		head = title
	}
	if _, err := j.d.Store.AppendPost(store.WithAt(ctx, at), scope, ab.Post{TopicID: applied.Topic.ID, Author: ab.AuthorAfi,
		Kind: ab.PostNew, Item: ab.Item{TopicID: applied.Topic.ID, Kind: ab.ItemNew, Head: []ab.Segment{ab.T(head)}}}); err != nil {
		return "", err
	}
	return applied.Topic.ID, nil
}

// digest writes the whole run as one thread with one digest post.
func (j *Jobs) digest(ctx context.Context, svc *topics.Service, scope ab.Scope, ch ab.Topic, base string, at time.Time, items []RunItem) (string, error) {
	title := capital(ch.Title) + " for " + at.Format("Jan 2")
	var detail []ab.Segment
	n := 0
	for _, it := range items {
		t := clip(oneLine(it.Title), maxTitleRunes)
		s := clip(oneLine(it.Summary), maxTextRunes)
		if t == "" && s == "" {
			continue
		}
		n++
		line := "• " + t
		if s != "" && t != "" {
			line += ": " + s
		} else if t == "" {
			line = "• " + s
		}
		detail = append(detail, ab.T(line+"\n"))
	}
	if n == 0 {
		return "", fmt.Errorf("afibrain: a digest needs an item")
	}
	count := fmt.Sprintf("%d items", n)
	if n == 1 {
		count = "1 item"
	}
	applied, err := svc.Apply(ctx, scope, topics.Update{Key: base + ":digest:" + at.UTC().Format("2006-01-02T15:04:05"),
		Title: title, Kind: ab.KindGeneric, Channel: ch.ID, At: at,
		Facts: []store.FactInput{{Slot: "status", Value: count}}})
	if err != nil {
		return "", err
	}
	if _, err := j.d.Store.AppendPost(store.WithAt(ctx, at), scope, ab.Post{TopicID: applied.Topic.ID, Author: ab.AuthorAfi,
		Kind: ab.PostDigest, Item: ab.Item{TopicID: applied.Topic.ID, Kind: ab.ItemNew,
			Head: []ab.Segment{ab.R(ab.RefNumber, fmt.Sprint(n)), ab.T(strings.TrimPrefix(count, fmt.Sprint(n)) + " in #" + ch.Title)}, Detail: detail}}); err != nil {
		return "", err
	}
	return applied.Topic.ID, nil
}

// clip cuts text to at most n runes.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n]))
}

// capital capitalizes a word.
func capital(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// OnRun records a finished run of an agent Automation (automation.OnRunDone
// hands it over): a done run's report detail holds a RunOutput as JSON,
// which becomes threads in the channel, dated when the run finished. A run
// of any other automation, or one that did not finish done, writes nothing.
func (j *Jobs) OnRun(ctx context.Context, run automation.Run) ([]string, error) {
	if run.Phase != automation.PhaseOver || run.Outcome != automation.OutcomeDone || !strings.HasPrefix(run.AutomationID, automationPrefix) {
		return nil, nil
	}
	ch, err := j.ChannelOf(ctx, ab.ScopePersonal, run.AutomationID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out RunOutput
	detail := strings.TrimSpace(run.Detail)
	if err := json.Unmarshal([]byte(detail), &out); err != nil {
		// The report may wrap its JSON in a sentence.
		start, end := strings.Index(detail, "{"), strings.LastIndex(detail, "}")
		if start < 0 || end <= start {
			return nil, errors.New("afibrain: the run reported no items")
		}
		if err := json.Unmarshal([]byte(detail[start:end+1]), &out); err != nil {
			return nil, fmt.Errorf("afibrain: the run's items did not read: %w", err)
		}
	}
	out.At = run.Finished
	return j.RecordRun(ctx, ab.ScopePersonal, ch.ID, out)
}

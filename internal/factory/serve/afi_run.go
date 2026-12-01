package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/provider"
)

func (h *Handler) startConfiguredAfi() {
	if h.config.Store == nil || h.config.AfiBriefRun == nil {
		return
	}
	viewers, err := h.config.Store.AfiViewers()
	if err != nil {
		return
	}
	now := h.clock()
	for _, view := range viewers {
		q := view.Brief.Quote
		if q.Overrun == nil && !q.NextRun.IsZero() && now.Before(q.ExpiresAt) {
			h.startAfi()
			return
		}
	}
}

func (h *Handler) startAfi() {
	if h.config.Store == nil || h.config.AfiBriefRun == nil || h.config.AfiBriefModel == nil || h.config.AfiBriefPrice == nil {
		return
	}
	h.afiMu.Lock()
	defer h.afiMu.Unlock()
	if h.stopAfi != nil || h.afiClosed {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	h.stopAfi = func() {
		cancel()
		<-done
	}
	guard.Go("Afi briefs", func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			h.runAfi(ctx, h.clock())
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	})
}

func (h *Handler) closeAfi() {
	h.afiMu.Lock()
	h.afiClosed = true
	stop := h.stopAfi
	h.afiMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (h *Handler) runAfi(ctx context.Context, now time.Time) {
	all, err := h.config.Store.AfiViewers()
	if err != nil {
		return
	}
	for person, state := range all {
		if ctx.Err() != nil {
			return
		}
		q := state.Brief.Quote
		if q.Overrun == nil && !q.NextRun.IsZero() && !q.NextRun.After(now) && now.Before(q.ExpiresAt) &&
			q.Model == h.config.AfiBriefModel() && (h.mode() == api.FactorySolo || h.isMember(person)) {
			h.runAfiBrief(ctx, now, person, state)
		}
	}
}

type afiTaskFact struct {
	factory.AfiReference
	Title string `json:"title"`
	State string `json:"state"`
	Rev   int    `json:"rev"`
}

func (h *Handler) afiInput(person string, day *factory.AfiToday) (string, []factory.AfiReference, error) {
	viewer := h.viewerOf(person)
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return "", nil, err
	}
	loc, err := time.LoadLocation(day.Timezone)
	if err != nil {
		return "", nil, err
	}
	facts := []afiTaskFact{}
	for _, ws := range all {
		if ws.ArchivedAt != nil || !inWorkstream(viewer, ws) {
			continue
		}
		tasks, err := h.config.Store.WorkstreamTasks(ws.ID)
		if err != nil {
			return "", nil, err
		}
		for _, task := range tasks {
			if _, isJob := factory.IsJobTask(task.ID); isJob {
				continue
			}
			day.Counts[task.State]++
			ref := factory.AfiReference{Workstream: ws.ID, ID: task.ID}
			day.References = append(day.References, ref)
			if afiOnDate(task.DoneAt, day.Date, loc) {
				day.Completed = append(day.Completed, ref)
			}
			if task.CameFrom.OrderID != "" && task.CameFrom.Run > 0 && afiOnDate(task.CreatedAt, day.Date, loc) {
				order := factory.AfiReference{Workstream: ws.ID, ID: task.CameFrom.OrderID}
				day.OrderRuns = append(day.OrderRuns, factory.AfiOrderRun{AfiReference: order, Run: task.CameFrom.Run})
			}
			facts = append(facts, afiTaskFact{AfiReference: ref, Title: task.Title, State: task.State, Rev: task.Rev})
		}
	}
	slices.SortFunc(facts, func(a, b afiTaskFact) int {
		if a.Workstream == b.Workstream {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.Workstream, b.Workstream)
	})
	var input strings.Builder
	refs := []factory.AfiReference{}
	for _, fact := range facts {
		line, err := json.Marshal(fact)
		if err != nil {
			return "", nil, err
		}
		if input.Len()+len(line)+1 > factory.AfiBriefInputBytes {
			break
		}
		input.Write(line)
		input.WriteByte('\n')
		refs = append(refs, fact.AfiReference)
	}
	return input.String(), refs, nil
}

func afiOnDate(timestamp, date string, loc *time.Location) bool {
	at, err := time.Parse(time.RFC3339, timestamp)
	return err == nil && at.In(loc).Format(time.DateOnly) == date
}

func (h *Handler) runAfiBrief(ctx context.Context, now time.Time, person string, state store.AfiViewer) {
	q := state.Brief.Quote
	if q.Overrun != nil {
		return
	}
	key := h.orgModelKey()
	if key == "" {
		return
	}
	loc, err := time.LoadLocation(q.Timezone)
	if err != nil {
		return
	}
	day := factory.AfiToday{
		Space: q.Space, Timezone: q.Timezone, Date: now.In(loc).Format(time.DateOnly), RecordedAt: now,
		Entries: []factory.AfiBriefEntry{}, References: []factory.AfiReference{}, Completed: []factory.AfiReference{},
		OrderRuns: []factory.AfiOrderRun{}, Counts: map[string]int{},
	}
	input, refs, err := h.afiInput(person, &day)
	if err != nil {
		return
	}
	// An unattended observation can use the organization's watched repositories.
	// It has no private GitHub session, so it binds only those jobs.
	watched, err := h.config.Store.Repos()
	if err != nil {
		return
	}
	if err := h.bindTodayJobs(h.viewerOf(person), &day, loc, func(repo string) bool {
		return afiWatchedRepo(watched, repo)
	}); err != nil {
		return
	}
	sum := sha256.Sum256([]byte(input))
	revision := hex.EncodeToString(sum[:])
	if state.LastInput == revision || input == "" {
		h.reserveAfi(person, day, state, "", "", false)
		return
	}
	spending, err := h.config.Store.Spending()
	if err != nil || spending.AutoStartMaxUSD != nil && q.RunUSD > *spending.AutoStartMaxUSD {
		h.reserveAfi(person, day, state, "", "", false)
		return
	}
	priceCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	price, err := h.config.AfiBriefPrice(priceCtx, key, q.Model)
	cancel()
	if err != nil || !(price.Prompt >= 0 && price.Completion >= 0) ||
		price.Prompt > state.Brief.Price.Prompt || price.Completion > state.Brief.Price.Completion {
		h.reserveAfi(person, day, state, "", "", false)
		return
	}
	// Pricing can require a network read. Check current membership and scope
	// again before reserving spend or sending the captured facts.
	visible, err := h.afiVisibleWorkstreams(h.viewerOf(person))
	if err != nil || !afiDayVisible(day, visible) || ctx.Err() != nil ||
		(h.mode() != api.FactorySolo && !h.isMember(person)) {
		return
	}
	id := q.ID + ":" + q.NextRun.UTC().Format(time.RFC3339Nano)
	if !h.reserveAfi(person, day, state, revision, id, true) {
		return
	}
	call, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	approvedPrice := state.Brief.Price
	approvedPrice.QuoteID, approvedPrice.RunUSD = q.ID, q.RunUSD
	text, usd, err := h.config.AfiBriefRun(call, key, q.Model, input, approvedPrice)
	known := usd >= 0 && !math.IsInf(usd, 0) && (err == nil || usd > 0 || errors.Is(err, provider.ErrQuotePrompt) || errors.Is(err, provider.ErrQuoteUnsupported))
	if !known {
		// Keep the debit reserved and require a fresh approval after an
		// unconfirmed provider receipt, even after a scheduler restart.
		if errors.Is(err, provider.ErrQuoteUnconfirmed) {
			if saveErr := h.config.Store.EditAfi(person, func(cur *store.AfiViewer) error {
				if cur.Brief.Quote.ID == q.ID && cur.Brief.Quote.Rev == q.Rev {
					cur.Brief.Quote.NextRun = time.Time{}
				}
				return nil
			}); saveErr != nil {
				slog.Error("could not hold unconfirmed Afi brief quote", "quote", q.ID, "error", saveErr)
			}
		}
		return
	}
	ceiling := q.RunUSD * (1 + provider.QuoteOverrunMargin)
	var overrun *factory.AfiQuoteOverrun
	if usd > ceiling {
		overrun = &factory.AfiQuoteOverrun{QuoteID: q.ID, Model: q.Model, ApprovedUSD: q.RunUSD, CeilingUSD: ceiling, ActualUSD: usd}
	}
	entry := factory.AfiBriefEntry{
		At: now, Kind: state.NextKind, Paragraphs: strings.FieldsFunc(text, func(r rune) bool { return r == '\n' }),
		References: refs, InputRevision: revision, Model: q.Model, SpendUSD: usd,
	}
	if saveErr := h.config.Store.EditAfi(person, func(cur *store.AfiViewer) error {
		for i := range cur.Debits {
			if cur.Debits[i].ID == id {
				cur.Debits[i].USD, cur.Debits[i].Overrun = usd, overrun
			}
		}
		if overrun != nil && cur.Brief.Quote.ID == q.ID {
			cur.Brief.Quote.Overrun = overrun
		}
		if err == nil && usd <= q.RunUSD && strings.TrimSpace(text) != "" {
			stored := cur.Today[afiDayKey(day.Timezone, day.Date)]
			stored.Entries = append(stored.Entries, entry)
			stored.Rev++
			cur.Today[afiDayKey(day.Timezone, day.Date)] = stored
		}
		return nil
	}); saveErr != nil {
		slog.Error("could not settle Afi brief spend", "quote", q.ID, "actual_usd", usd, "error", saveErr)
	}
}

var errAfiRunMoved = errors.New("Afi run already moved")

// A run consumes its schedule slot and reserves the approved maximum before
// contacting the provider. A restart after reservation cannot retry the call.
func (h *Handler) reserveAfi(person string, day factory.AfiToday, old store.AfiViewer, revision, id string, paid bool) bool {
	admitted := false
	err := h.config.Store.EditAfi(person, func(cur *store.AfiViewer) error {
		now := h.clock()
		q := &cur.Brief.Quote
		prior := old.Brief.Quote
		if q.Overrun != nil || q.ID != prior.ID || q.Rev != prior.Rev || !q.NextRun.Equal(prior.NextRun) ||
			!now.Before(q.ExpiresAt) || q.Model != h.config.AfiBriefModel() {
			return errAfiRunMoved
		}
		q.NextRun, cur.NextKind = afiNext(q.AfiBriefSettings, now)
		if cur.Today == nil {
			cur.Today = map[string]factory.AfiToday{}
		}
		key := afiDayKey(day.Timezone, day.Date)
		priorDay := cur.Today[key]
		day.Rev = priorDay.Rev + 1
		day.Entries = priorDay.Entries
		if day.Entries == nil {
			day.Entries = []factory.AfiBriefEntry{}
		}
		cur.Today[key] = day

		cutoff := now.Add(-24 * time.Hour)
		cur.Notes = slices.DeleteFunc(cur.Notes, func(at time.Time) bool { return at.Before(cutoff) })
		var spent float64
		for _, debit := range cur.Debits {
			if !debit.At.Before(cutoff) {
				spent += debit.USD
			}
		}
		if paid && cur.LastInput != revision && spent+q.RunUSD <= q.DailyCapUSD &&
			(old.NextKind != "write_through_day" || len(cur.Notes) < q.NotesPerDay) {
			cur.Debits = append(cur.Debits, store.AfiDebit{ID: id, At: now, USD: q.RunUSD})
			cur.LastInput = revision
			if old.NextKind == "write_through_day" {
				cur.Notes = append(cur.Notes, now)
			}
			admitted = true
		}
		return nil
	})
	return err == nil && admitted
}

func afiDayKey(zone, date string) string { return zone + ":" + date }

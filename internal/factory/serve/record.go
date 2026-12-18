package serve

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

func (h *Handler) audit(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.config.Record != nil) {
		return
	}
	var since time.Time
	if words := r.URL.Query().Get("since"); words != "" {
		var err error
		since, err = time.Parse(time.RFC3339Nano, words)
		if err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "since must be an RFC3339 timestamp")
			return
		}
	}
	format := r.URL.Query().Get("format")
	if format != "" && format != "json" && format != "csv" {
		h.fail(w, http.StatusUnprocessableEntity, "format must be json or csv")
		return
	}
	_, viewer := h.repoAccess(r, nil)
	events, err := h.config.Record.Since(r.Context(), since)
	if h.failed(w, err) {
		return
	}
	if viewer || h.workstreamsMatter() {
		events = h.filterAudit(r, events)
	}
	// Redacted before the filters and the kind rewrite below: a machine name
	// must not be probeable through ?on=runner:<id>, and Took is what carries
	// the old machine detail.
	events = filterActivity(r, h.recordsForViewer(r, h.orgRecordVisible(r, events)))
	if h.authFailed(w, r) {
		return
	}
	if r.URL.Path == "/v1/activity" {
		for i := range events {
			switch events[i].Kind {
			case record.Took:
				events[i].Kind = record.Assigned
			case record.Released:
				events[i].Kind = record.Unassigned
			}
		}
	}
	if format == "csv" {
		var data bytes.Buffer
		if h.failed(w, writeAuditCSV(&data, events)) {
			return
		}
		h.sendAuditCSV(w, data.Bytes())
		return
	}
	actors := make([]string, 0, len(events))
	for _, e := range events {
		actors = append(actors, e.Handle)
	}
	h.write(w, http.StatusOK, struct {
		Factory api.Factory                      `json:"factory"`
		Events  []record.Event                   `json:"events"`
		People  map[string]factory.PersonSummary `json:"people,omitempty"`
	}{h.factory, events, h.signedInPeople(actors)})
}

// writeAuditCSV matches record.CSV's columns so a filtered export is the
// same file with rows removed, not a second dialect.
func writeAuditCSV(out io.Writer, events []record.Event) error {
	return record.WriteCSV(context.Background(), out, events)
}

func (h *Handler) sendAuditCSV(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="factory-record.csv"`)
	w.Header().Set("X-Factory-Address", h.factory.Address)
	w.Header().Set("X-Factory-Version", h.factory.Version)
	_, _ = w.Write(data)
}

func (h *Handler) recordApproval(r *http.Request, it factory.Item, edited bool) (string, error) {
	if h.config.Record == nil {
		if h.config.RecordApproval != nil {
			return h.config.RecordApproval(r.Context(), it.ID, edited)
		}
		return "", errors.New("approval requires a factory record")
	}
	handle, err := h.callerHandle(r)
	if err != nil {
		return "", err
	}
	detail := "proof"
	if factory.ReadinessPending(it) {
		detail = "ready_for_review · mark the reviewed draft ready; no push or merge"
	}
	if it.State != factory.StateLanded {
		detail = "plan"
		if it.QKind == factory.QKindAskFirst {
			detail = "start · " + it.AskedFirstReason
		}
	}
	actor := record.Actor{}
	// THIS COMPUTER'S APPROVAL IS KNOWN BY ITS MARK: the one its approval
	// was given under, checked where the person pressed, or the caller here
	// being this computer's person. Never by the name it is shown under.
	if it.Approval != nil && it.Approval.Local && it.Approval.State == "approving" || handle == "" && h.localFolderApprover(r, it) {
		handle, actor = "", record.Actor{Kind: record.ActorComputer, Name: "this computer"}
	}
	if it.Approval != nil && it.Approval.Automatic {
		handle, actor = "", record.Actor{Kind: "factory"}
		detail += " · Auto mode"
	}
	if edited {
		detail += " · edited"
	}
	event, err := h.config.Record.Append(r.Context(), record.Event{Kind: record.Approved, Job: it.ID, Actor: actor, Handle: handle, Cost: jobCost(it), Detail: detail, Commit: it.HeadCommit})
	return event.ID, err
}

func jobCost(it factory.Item) float64 {
	if it.Stream != nil {
		return it.Stream.Spent
	}
	return 0
}

// The identity is resolved before touching the job, and only a verb the door
// accepted enters the history. An approve-step yes uses the same receipt as
// approve, written after the answer door accepts.
func (h *Handler) recordAction(r *http.Request, it factory.Item, kind, detail string, door func() error) error {
	if h.config.Record == nil {
		return door()
	}
	handle, err := h.callerHandle(r)
	if err != nil {
		return err
	}
	if err := door(); err != nil {
		return err
	}
	_, err = h.config.Record.Append(r.Context(), record.Event{Kind: kind, Job: it.ID, Handle: handle, Cost: jobCost(it), Detail: detail})
	return err
}

func (h *Handler) recordedID(door func(int) error, kind string) jobAction {
	return func(w http.ResponseWriter, r *http.Request, it factory.Item) {
		h.finish(w, h.recordAction(r, it, kind, "", func() error { return door(it.ID) }))
	}
}

func (h *Handler) requestChanges(w http.ResponseWriter, r *http.Request, it factory.Item) {
	if h.refuseHostedProof(w, it) {
		return
	}
	if words, ok := h.words(w, r, it, "request_changes"); ok {
		h.finish(w, h.recordAction(r, it, record.RequestChanges, words, func() error { return h.seam.SendBack(it.ID, words) }))
	}
}

func (h *Handler) recordedWords(door func(int, string) error, kind string) jobAction {
	return func(w http.ResponseWriter, r *http.Request, it factory.Item) {
		if words, ok := h.words(w, r, it, "request_changes"); ok {
			h.finish(w, h.recordAction(r, it, kind, words, func() error { return door(it.ID, words) }))
		}
	}
}

// A yes through Answer is still consent at an approve step. The receipt is
// written only after that door accepts, so a refused yes leaves no approved event.
func (h *Handler) recordAnswer(r *http.Request, it factory.Item, yes bool, words string) error {
	return h.recordAnswerBy(r, yes, words, func() (factory.Item, error) {
		return it, h.seam.Answer(it.ID, yes, words)
	})
}

// recordAnswerBy is recordAnswer through any door that answers: door makes the
// write and hands back the job as it stood when its question was answered,
// which the receipt and the kept answer name. A door that refuses leaves no
// receipt and keeps no answer.
func (h *Handler) recordAnswerBy(r *http.Request, yes bool, words string, door func() (factory.Item, error)) error {
	handle, err := h.callerHandle(r)
	if err != nil {
		return err
	}
	it, err := door()
	if err != nil {
		return err
	}
	eventID := ""
	at := time.Now()
	if h.workers != nil {
		at = h.workers.now()
	}
	if yes && it.QKind == factory.QKindApprove {
		eventID, err = h.recordApproval(r, it, false)
		if err != nil {
			return err
		}
	} else if h.config.Record != nil {
		event, err := h.config.Record.Append(r.Context(), record.Event{Kind: record.Answered, Job: it.ID, Handle: handle, Cost: jobCost(it), Detail: words})
		if err != nil {
			return err
		}
		eventID, at = event.ID, event.At
	}
	text := words
	if text == "" {
		if yes {
			text = "yes"
		} else {
			text = "no"
		}
	}
	return h.keepAnswered(it, factory.Answer{By: handle, Text: text, At: at, Event: eventID})
}

func (h *Handler) keepAnswered(it factory.Item, answer factory.Answer) error {
	if h.config.Store == nil {
		return nil
	}
	// Keep the ask as it stood before the answer cleared the open gate.
	qs := api.FromItem(it).Questions
	id := api.QuestionID(it)
	return h.config.Store.Update(it.ID, func(cur *factory.Item) error {
		for _, q := range qs {
			if q.Answer != nil || (q.With != "" && q.With != factory.AskedYou) {
				continue
			}
			// Queueing another round replaces the active follow-up. Keep
			// its original report with the question the person resolved.
			if factory.FollowDecision(it) && it.FollowUp.Reason != q.Text {
				q.Why = it.FollowUp.Reason
			}
			q.ID, q.State = id, "answered"
			kept := answer
			q.Answer = &kept
			cur.AnsweredQuestions = append(cur.AnsweredQuestions, q)
		}
		if len(cur.AnsweredQuestions) > factory.AnswersMost {
			cur.AnsweredQuestions = cur.AnsweredQuestions[len(cur.AnsweredQuestions)-factory.AnswersMost:]
		}
		return nil
	})
}

// filterActivity drives both the Activity list and its CSV export.
func filterActivity(r *http.Request, events []record.Event) []record.Event {
	out := make([]record.Event, 0, len(events))
	query := r.URL.Query()
	for _, event := range events {
		if kind := query.Get("kind"); kind != "" && event.Kind != kind && event.Verb != kind {
			continue
		}
		if person := query.Get("person"); person != "" && factory.NormalizeHandle(person) != factory.NormalizeHandle(event.Handle) {
			continue
		}
		if object := query.Get("on"); object != "" && event.Object != object {
			continue
		}
		if day := query.Get("when"); day != "" && event.At.UTC().Format("2006-01-02") != day {
			continue
		}
		out = append(out, event)
	}
	return out
}

package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/redact"
	"github.com/Agent-Field/codeaf/internal/session"
)

// approvalBatchRevision is scoped to this hold of the conversation because
// otherwise consent ids and step counters can repeat after a restart. Callers
// hold the app mutex. An empty revision keeps the old per-row answer door.
func (live *appLive) approvalBatchRevision(batch string) string {
	if live.conn.consentBatch == nil {
		return ""
	}
	if live.batchEpoch == "" {
		live.batchEpoch = rand.Text()
	}
	return live.batchEpoch + ":" + batch
}

func (b *appBackend) AnswerApprovalBatch(p appwire.ApprovalBatchAnswer) (appwire.ApprovalBatchResult, error) {
	var out appwire.ApprovalBatchResult
	if _, org, hosted := appwire.ParseHostedAgentID(p.Agent); hosted {
		return out, b.RefuseHostedAction(org)
	}
	a, endRead, err := b.findCrewOwner(p.Agent)
	if err != nil {
		return out, err
	}
	defer endRead()
	a.gate.Lock()
	defer a.gate.Unlock()

	var transcript string
	var live *appLive
	b.locked(func() { transcript, live = a.transcript, a.live })
	if transcript == "" {
		return out, appwire.Errorf(appwire.CodeConflict, "the conversation has no saved transcript")
	}
	data, err := json.Marshal(p)
	if err != nil {
		return out, appEngineError(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	id := fmt.Sprintf("approval-batch:%x", sha256.Sum256([]byte(p.ClientID)))
	kept, err := b.readAppFooters(transcript)
	if err != nil {
		return out, appEngineError(err)
	}
	for _, f := range kept {
		if f.Entry.ID == id && f.Entry.PermissionBatch != nil {
			if f.Entry.Agent != p.Agent || f.BatchRequest != digest {
				return out, appwire.Errorf(appwire.CodeConflict, "this client_id already names a different batch answer")
			}
			return appwire.ApprovalBatchResult{EntryID: id, Receipt: *f.Entry.PermissionBatch}, nil
		}
	}
	if live == nil {
		return out, staleApprovalBatch()
	}
	if live.conn.consentBatch == nil {
		return out, appwire.Errorf(appwire.CodeUnknownMethod, "this conversation cannot answer approval batches")
	}
	batch, receipt, answers, err := b.prepareApprovalBatch(live, p)
	if err != nil {
		return out, err
	}
	entry := appwire.Entry{
		ID: id, Agent: p.Agent, Kind: appwire.EntryReceipt, At: receipt.At,
		Turn: receipt.Turn, Text: "Answered a batch of permission requests", PermissionBatch: &receipt,
	}

	err = live.conn.consentBatch.ResolveConsentBatch(batch, answers, func() error {
		if err := b.keepEntriesInTranscript(transcript, p.Agent, []appwire.Entry{entry}, "", appKeptFooter{BatchRequest: digest}); err != nil {
			return err
		}
		for _, row := range p.Rows {
			live.batchReceipted.Store(row.BatchItem, true)
		}
		return nil
	})
	if errors.Is(err, session.ErrConsentBatchChanged) {
		return out, staleApprovalBatch()
	}
	if err != nil {
		return out, appEngineError(err)
	}
	live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: entry})
	return appwire.ApprovalBatchResult{EntryID: id, Receipt: receipt}, nil
}

func staleApprovalBatch() error {
	return appwire.Errorf(appwire.CodeConflict, "the pending approval batch changed; read asks.list again")
}

func (b *appBackend) prepareApprovalBatch(live *appLive, p appwire.ApprovalBatchAnswer) (batch string, receipt appwire.PermissionBatchReceipt, answers []session.Answer, err error) {
	at := b.now().UTC()
	b.locked(func() {
		err = staleApprovalBatch()
		parent, open := live.questions[p.ID]
		if !open || parent.Kind != session.QuestionConsent || live.answered[p.ID] != "" ||
			live.approvalBatchRevision(parent.Batch) != p.Rev {
			return
		}
		items, _ := b.batchLocked(live, parent)
		receipt = appwire.PermissionBatchReceipt{Ask: p.ID, Turn: live.turn, At: at, Source: appwire.AskSource{Kind: "reply"}}
		if parent.Subject.Kind == session.SubjectNode && parent.Subject.ID != 0 {
			receipt.Source = appwire.AskSource{Kind: "task", Task: appTaskID(p.Agent, parent.Subject.ID)}
		}
		for _, item := range items {
			if item.State != "" {
				continue
			}
			i := len(answers)
			q, exists := live.questions[item.ID]
			if i >= len(p.Rows) || p.Rows[i].BatchItem != item.ID || !exists ||
				live.answered[item.ID] != "" || q.SecretAnswer() {
				return
			}
			option := p.Rows[i].Option
			key, validationErr := appValidateQuestionAnswer(item.ID, q, option, "", "")
			if validationErr != nil {
				err = validationErr
				return
			}
			state := "denied"
			if option == appwire.OptionAllowOnce {
				state = "allowed"
			}
			receipt.Rows = append(receipt.Rows, appwire.PermissionBatchRow{BatchItem: item.ID, Words: item.Presentation.Words, State: state})
			answers = append(answers, session.Answer{
				At: at, Kind: q.Kind, ID: q.ID, Ref: q.Ref, Ask: q.Ask, Key: key, Picked: []string{key},
				Change: redact.Secrets(p.Why), DecidedBy: session.DecidedByPerson,
			})
		}
		if len(answers) == len(p.Rows) && len(answers) > 0 {
			err = nil
			batch = parent.Batch
		}
	})
	return
}

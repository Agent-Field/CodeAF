package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func TestOutboxSendsInOrderKeepsUnreachableAndFailsRefused(t *testing.T) {
	var sent []string
	reachable := map[string]bool{"f-up": true}
	o := &appFactoryOutbox{
		path:    filepath.Join(t.TempDir(), "factory-outbox.json"),
		stopped: func() bool { return true },
		now:     time.Now,
		send: func(_ context.Context, a appwire.FactoryJobAnswerParams) error {
			if !reachable[a.Factory] {
				return appwire.Errorf(appwire.CodeUnreachable, "the factory is not answering")
			}
			if a.QuestionID == "q-old" {
				return appwire.Errorf(appwire.CodeConflict, "that question was answered")
			}
			sent = append(sent, a.QuestionID)
			return nil
		},
	}
	o.started = true // no background loop in a test
	for _, a := range []appwire.FactoryJobAnswerParams{
		{Factory: "f-up", Job: 1, QuestionID: "q1", Words: "yes"},
		{Factory: "f-down", Job: 2, QuestionID: "q2", Words: "later"},
		{Factory: "f-up", Job: 3, QuestionID: "q-old", Words: "too late"},
		{Factory: "f-up", Job: 4, QuestionID: "q4", Words: "go"},
	} {
		if _, err := o.add(a); err != nil {
			t.Fatal(err)
		}
	}
	if waiting := o.flush(context.Background()); !waiting {
		t.Fatal("the unreachable factory's reply is no longer waiting")
	}
	if len(sent) != 2 || sent[0] != "q1" || sent[1] != "q4" {
		t.Fatalf("sent %v", sent)
	}
	left, err := o.read()
	if err != nil || len(left) != 2 {
		t.Fatalf("left %+v (%v)", left, err)
	}
	if left[0].Answer.QuestionID != "q2" || left[0].State != "waiting" || left[0].Tries != 1 {
		t.Fatalf("unreachable reply %+v", left[0])
	}
	if left[1].Answer.QuestionID != "q-old" || left[1].State != "failed" || left[1].Error == "" {
		t.Fatalf("refused reply %+v", left[1])
	}
}

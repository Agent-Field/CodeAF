package lease

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/run"
)

// StepMessage keeps a person's words for job id's step on the job until the
// worker running it hears them ([factory.QueueStepMessage]); the worker is
// handed them as [SignalStepMessage] on its next beat. It answers the
// message's id. The job's chat rule applies, as to a reply to its manager.
func (d *Desk) StepMessage(id int, from, step, words string, round int) (string, error) {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	msg := "step_" + hex.EncodeToString(token[:])
	err := d.change(func(_ *document, now time.Time) (bool, error) {
		return false, d.store.Update(id, func(it *factory.Item) error {
			if err := run.CheckWriteAccess(*it, "chat"); err != nil {
				return err
			}
			if err := factory.RefuseDropped(*it); err != nil {
				return err
			}
			return factory.QueueStepMessage(it, factory.StepMessage{ID: msg, Step: step, Round: round, From: from, Text: words, At: now})
		})
	})
	if err != nil {
		return "", err
	}
	return msg, nil
}

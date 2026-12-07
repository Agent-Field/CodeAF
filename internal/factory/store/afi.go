package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type AfiApproval struct {
	Quote factory.AfiBriefQuote
	Price factory.AfiPrice
}

type AfiDebit struct {
	ID      string
	At      time.Time
	USD     float64
	Overrun *factory.AfiQuoteOverrun
}

type AfiAskCache struct {
	PendingUntil time.Time
	Revision     string
	Context      factory.AfiAskContext
}

type AfiViewer struct {
	AskContextHeldQuote string
	AskContexts         map[string]AfiAskCache
	Connections         map[string]AfiSourceGrant
	CaptureQuotes       map[string]factory.AfiCaptureQuote
	Brief               AfiApproval
	Quotes              map[string]AfiApproval
	Debits              []AfiDebit
	LastInput           string
	Notes               []time.Time
	NextKind            string
	Today               map[string]factory.AfiToday
	Sources             map[string]factory.AfiSource
	// PreviewQuotes are brief-preview prices answered and not yet used, with
	// the per-token price each was read at; LastPreview is the latest sample.
	PreviewQuotes map[string]AfiPreviewApproval `json:",omitempty"`
	LastPreview   *factory.AfiBriefPreview      `json:",omitempty"`
}

// AfiPreviewApproval is one preview quote and the price it was read at.
type AfiPreviewApproval struct {
	Quote factory.AfiBriefPreviewQuote
	Price factory.AfiPrice
}

const afiFile = "afi.json"

func (st *Store) AfiViewers() (map[string]AfiViewer, error) {
	out := map[string]AfiViewer{}
	raw, err := os.ReadFile(filepath.Join(st.root, afiFile))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

// EditAfi serializes consent and spend changes with the durable run reservation.
func (st *Store) EditAfi(viewer string, change func(*AfiViewer) error) error {
	return st.underLock(filepath.Join(st.root, "afi.lock"), func() error {
		all, err := st.AfiViewers()
		if err != nil {
			return err
		}
		cur := all[viewer]
		if err := change(&cur); err != nil {
			return err
		}
		all[viewer] = cur
		raw, err := json.Marshal(all)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, afiFile), append(raw, '\n'))
	})
}

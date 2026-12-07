package clientrun

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

const phoneEventCapacity = 256

type phoneEvent struct {
	Agent      string `json:"-"`
	Kind       string `json:"kind"`
	MessageID  string `json:"message_id,omitempty"`
	Settlement string `json:"settlement,omitempty"`
	Anchor     string `json:"anchor,omitempty"`
}

type phoneEventLog struct {
	epoch string
	next  uint64
	ring  [phoneEventCapacity]phoneEvent
}

// RecordPhoneEvent keeps only invalidation metadata. Payloads are fetched anew
// through the method and holder checks when the phone sees a change.
func (r *Runner) RecordPhoneEvent(data any) {
	if !r.cfg.Live {
		return
	}
	var event phoneEvent
	switch v := data.(type) {
	case appwire.EntryAdded:
		event = phoneEvent{Agent: v.Entry.Agent, Kind: appwire.EventEntryAdded}
		if v.Entry.ClientID != "" {
			switch v.Entry.Kind {
			case appwire.EntrySteer:
				event.Settlement = v.Entry.State
			case appwire.EntryUser:
				event.Settlement = "entered"
			case appwire.EntryError:
				event.Settlement = "failed"
			}
			if event.Settlement != "" {
				event.MessageID, event.Anchor = v.Entry.ClientID, v.Entry.ID
			}
		}
	case appwire.AskOpened:
		event = phoneEvent{Agent: v.Ask.Agent, Kind: appwire.EventAskOpened}
	case appwire.AskClosed:
		event = phoneEvent{Agent: v.Agent, Kind: appwire.EventAskClosed}
	case appwire.TurnDone:
		event = phoneEvent{Agent: v.Agent, Kind: appwire.EventTurnDone}
	default:
		return
	}
	if event.Agent == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	log := &r.phoneLog
	log.ring[log.next%phoneEventCapacity] = event
	log.next++
}

func (r *Runner) phoneEvents(c Client, agent, cursor string, limit int) (any, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	log := &r.phoneLog
	if log.epoch == "" {
		var key [16]byte
		if _, err := rand.Read(key[:]); err != nil {
			return nil, "failed"
		}
		log.epoch = hex.EncodeToString(key[:])
	}
	rows := []phoneEvent{}
	next := log.next
	if cursor != "" {
		epoch, seq, ok := strings.Cut(cursor, ".")
		after, err := strconv.ParseUint(seq, 10, 64)
		if !ok || err != nil || epoch != log.epoch || after > log.next || log.next-after > phoneEventCapacity {
			return nil, "cursor_reset"
		}
		for next = after; next < log.next && len(rows) < limit; next++ {
			event := log.ring[next%phoneEventCapacity]
			if event.Agent == agent && ((event.Kind != appwire.EventAskClosed && event.Kind != appwire.EventAskOpened) || allowsLiveRead(c, "asks.list")) {
				rows = append(rows, event)
			}
		}
	}
	return map[string]any{"events": rows, "cursor": log.epoch + "." + strconv.FormatUint(next, 10), "more": next < log.next}, ""
}

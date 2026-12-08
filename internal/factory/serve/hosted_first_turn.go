package serve

import (
	"bufio"
	"encoding/json"
	"errors"
	"hash/fnv"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/remote"
)

// A FIRST MESSAGE GOES ONLY WHERE IT WAS WRITTEN FOR. A chat's first message
// starts work the moment it lands, so a chat that was moved between the
// window's last look and its send would run that work in a project the person
// never picked, and a chat moved into a project its sender cannot see looks,
// from every list, exactly like one that is in none. So the window says where
// it expects the chat to be when it opens the wire for that message
// (?expect_project=<id>, "" for none), and this server checks the one record
// of where the chat is filed (store.HostedProjects) as the first call that
// starts a turn goes by, holding the same lock every filing holds
// (fileHostedChat) until the call is on its way to the chat. A chat filed
// anywhere else refuses that call in one sentence that never says where
// (api.HostedFirstTurnMoved), and nothing reaches the chat. Every frame after
// it passes untouched, as on any other wire.
//
// THE SAME CHECK HOLDS ON EVERY WIRE THAT CAN START A TURN. A person whose
// chat is shared with them (a guest's wire, hostedGuest.fromClient) is held
// exactly as the owner is (gateFirstTurn): their call must first pass the
// methods their verbs allow, and only a call that would reach the chat is then
// checked against where the chat is filed, under the same lock. A call their
// verbs refuse is refused as always and leaves the message still held.

// hostedPlacementStripes is how many locks the chats' placements share. A
// filing and a first message on one chat always take the same one; two chats
// rarely do, and then only wait a moment.
const hostedPlacementStripes = 64

// hostedFirstTurnUnchecked is said when where the chat is filed cannot be
// read: the message is held back, as one that might be in the wrong place.
const hostedFirstTurnUnchecked = "Where this chat is filed can't be checked just now. Nothing was sent to it."

// hostedFirstTurnWrite bounds how long a checked first message may take to
// reach the chat while its chat's filings wait.
const hostedFirstTurnWrite = hostedCallTimeout

// hostedFirstTurnMethods are the calls that start or steer a turn.
var hostedFirstTurnMethods = map[string]bool{
	remote.MethodSubmit:      true,
	remote.MethodSubmitBash:  true,
	remote.MethodSubmitImage: true,
	remote.MethodSubmitFiles: true,
	remote.MethodSubmitSetup: true,
	remote.MethodFollowUp:    true,
	remote.MethodSteer:       true,
	remote.MethodRunHarness:  true,
}

type hostedPlacementLocks struct {
	stripes [hostedPlacementStripes]sync.Mutex
}

// lock takes chat id's placement lock and answers its release.
func (l *hostedPlacementLocks) lock(id string) func() {
	sum := fnv.New32a()
	_, _ = sum.Write([]byte(id))
	mu := &l.stripes[sum.Sum32()%hostedPlacementStripes]
	mu.Lock()
	return mu.Unlock
}

// hostedPlacementLock takes chat id's placement lock where hosted chats run,
// and answers its release (a no-op where they do not).
func (h *Handler) hostedPlacementLock(id string) func() {
	if hc := h.config.Hosted; hc != nil && hc.state != nil {
		return hc.state.placements.lock(id)
	}
	return func() {}
}

// hostedExpectedProject is the project a wire's first message was written
// for, and whether the window named one at all ("" is none).
func hostedExpectedProject(r *http.Request) (string, bool) {
	query := r.URL.Query()
	if !query.Has("expect_project") {
		return "", false
	}
	return query.Get("expect_project"), true
}

// admitFirstTurn checks chat id is filed in expect and, only then, sends the
// call with send, all under the chat's placement lock. It answers the refusal
// a window reads, or "" when the call went (send's own error ends the wire).
func (h *Handler) admitFirstTurn(id, expect string, send func() error) (string, error) {
	unlock := h.hostedPlacementLock(id)
	defer unlock()
	links, err := h.config.Store.HostedProjects()
	if err != nil {
		log.Printf("hosted chats: where chat %s is filed could not be read for its first message: %v", id, err)
		return hostedFirstTurnUnchecked, nil
	}
	if links[id] != expect {
		return api.HostedFirstTurnMoved, nil
	}
	return "", send()
}

// hostedTurnAdmit sends a call that starts a turn only where it may go: it is
// admitFirstTurn bound to one chat and the project its window expects.
type hostedTurnAdmit func(send func() error) (string, error)

// hostedTurnAdmitFor is the check a wire opened with ?expect_project= holds
// its first turn to, and nil for a wire that holds nothing.
func (h *Handler) hostedTurnAdmitFor(r *http.Request, id string) hostedTurnAdmit {
	expect, gated := hostedExpectedProject(r)
	if !gated || h.config.Store == nil {
		return nil
	}
	return func(send func() error) (string, error) { return h.admitFirstTurn(id, expect, send) }
}

// gateFirstTurn carries a window's frames to the chat until the first call
// that starts a turn has been admitted (admit), answering each refused one
// itself. It answers false when the wire ended on the way.
func (p *hostedGuest) gateFirstTurn(reader *bufio.Reader, admit hostedTurnAdmit) bool {
	for {
		line, err := readHostedGuestLine(reader, hostedGuestHostLineCap)
		if errors.Is(err, errHostedGuestLineCap) {
			p.fatal(hostedGuestLongLine)
		}
		if err != nil {
			return false
		}
		var frame remote.Frame
		if json.Unmarshal(line, &frame) != nil || frame.Kind != "call" || !hostedFirstTurnMethods[frame.Method] {
			if _, err := p.host.Write(line); err != nil {
				return false
			}
			continue
		}
		sent, ok := p.admitTurn(frame.ID, line, admit, nil)
		if !ok {
			return false
		}
		if sent {
			return true
		}
	}
}

// admitTurn sends line, a call that starts a turn, through admit, after
// before (nil for nothing) and within a bounded write while the chat's
// filings wait. A refused call is answered to the window with admit's words.
// sent says the call went; ok is false when the wire ended on the way.
func (p *hostedGuest) admitTurn(id uint64, line []byte, admit hostedTurnAdmit, before func()) (sent, ok bool) {
	words, err := admit(func() error {
		if before != nil {
			before()
		}
		if conn, ok := p.host.(interface{ SetWriteDeadline(time.Time) error }); ok {
			_ = conn.SetWriteDeadline(time.Now().Add(hostedFirstTurnWrite))
			defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
		}
		_, err := p.host.Write(line)
		return err
	})
	if err != nil {
		return false, false
	}
	if words == "" {
		return true, true
	}
	result := struct {
		Kind  string `json:"kind"`
		ID    uint64 `json:"id"`
		Error string `json:"error"`
	}{"result", id, words}
	raw, _ := json.Marshal(result)
	return false, p.writeClient(append(raw, '\n')) == nil
}

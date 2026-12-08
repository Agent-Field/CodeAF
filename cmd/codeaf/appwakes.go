package main

import (
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/session"
)

// ── turns the conversation starts on its own ────────────────────────────────
//
// A conversation starts a turn nobody typed when something lands that it must
// answer: a task it handed out finishes, a crew's manager sends it a directive,
// a member's report wakes its manager, a member reads its first brief. The
// engine hands each such turn to whoever watches for them — across a
// connection, as a turn that connection did not start — the same stream a sent
// message gets back, and the terminal draws it as any other turn. The app does the same: a woken turn is a turn on
// the wire, with no message of the person's in front of it.
//
// A MEMBER THE PERSON PAUSED does not take one. The pause is the team's record
// (teamstore's Member.Paused) and the member's session holds team traffic
// before a turn starts; a turn woken some other way while it holds is stopped
// here at once. A turn the person's own words opened is not.

// appInterruptFor ends a conversation's turn through a named door, for a stop
// that is the app's own doing and not the person's stop key. A conversation
// that cannot name a door is stopped the plain way.
func appInterruptFor(conv appConversation, door session.StopDoor) {
	if doored, ok := conv.(interface{ InterruptFor(session.StopDoor) }); ok {
		doored.InterruptFor(door)
		return
	}
	conv.Interrupt()
}

// appWakeDoor is a conversation held in this process that hands over the
// turns it starts itself.
type appWakeDoor interface {
	WatchWakes() (<-chan (<-chan session.Event), func())
}

// appTurnElsewhere is one turn the app did not start: the words that opened
// it when another window sent some, and its events.
type appTurnElsewhere struct {
	attachments    []session.MessageAttachment
	from, clientID string
	said           string
	events         <-chan session.Event
}

// watchWakes adopts every turn the conversation starts on its own while it is
// held, and answers the function that stops watching.
//
// A CONVERSATION REACHED ACROSS A CONNECTION — every one the app opens — does
// not hand its wakes over as a local subscription: the engine announces each
// as a turn this connection did not start (internal/remote's wakelane.go), the
// same way it announces a turn another window sent. Both are adopted here, and
// a wake held only in this process is read from the session's own lane.
func (b *appBackend) watchWakes(a *appAgent, live *appLive) func() {
	if live.conn.Follow != nil {
		turns := live.conn.Follow()
		stop := make(chan struct{})
		guard.Go("app/wakes", func() {
			for {
				select {
				case <-stop:
					return
				case turn := <-turns:
					// A replay marker carries no turn: the welcome already
					// told the app what was running.
					if turn.Error != "" {
						b.removeOrgQueue(a, turn.ClientID)
						// Every window on the chat is told now, so the entry says
						// whose message it was.
						b.emit.Emit(appwire.EventEntryAdded, appwire.EntryAdded{Entry: appwire.Entry{
							ID: "queue-error:" + turn.ClientID, Agent: a.view.ID, Kind: appwire.EntryError,
							At: b.now(), Text: turn.Error + "\n\n" + turn.Said, From: turn.From,
						}})
						continue
					}
					if turn.Events == nil {
						continue
					}
					b.wokenTurn(a, live, appTurnElsewhere{said: turn.Said, from: turn.From, clientID: turn.ClientID, events: turn.Events, attachments: turn.Attachments})
				}
			}
		})
		var once sync.Once
		return func() { once.Do(func() { close(stop) }) }
	}
	door, ok := live.conn.Conv.(appWakeDoor)
	if !ok {
		return func() {}
	}
	lanes, stop := door.WatchWakes()
	guard.Go("app/wakes", func() {
		for events := range lanes {
			b.wokenTurn(a, live, appTurnElsewhere{events: events})
		}
	})
	return stop
}

// wokenTurn is one turn the app did not start, pumped like any other once the
// turn before it has said its last.
func (b *appBackend) wokenTurn(a *appAgent, live *appLive, elsewhere appTurnElsewhere) {
	events := elsewhere.events
	person := elsewhere.said != "" || len(elsewhere.attachments) > 0
	var done chan struct{}
	b.locked(func() { done = live.pumpDone })
	if done != nil {
		<-done
	}
	turn, n, id, ok := uint64(0), 0, "", false
	transcript := ""
	var view appwire.Agent
	b.locked(func() {
		if a.live != live || live.running || live.closed {
			return
		}
		ok = true
		id = a.view.ID
		// A woken turn answers under the person's last message, as the
		// listing names it: its answers follow the ones already there. A turn
		// another window sent is a message of the person's of its own.
		n = max(a.users-1, 0)
		if person {
			n = a.users
			a.users = n + 1
		}
		transcript = a.transcript
		live.running, live.stopping = true, false
		turn = b.turns.Add(1)
		live.turn, live.steps, live.steers = turn, 0, 0
		live.retries, live.retrySaid, live.retryPhase = 0, false, ""
		live.pumpDone = make(chan struct{})
		// A TURN THAT WAKES WHILE AN ASK WAITS ON THE PERSON STILL NEEDS THEM,
		// exactly as a turn the person sends does ([appBackend.startLocked]).
		// A woken turn's question can reach the question lane before this
		// turn is adopted here, and a crew member mostly runs woken turns: a
		// plain working would put "running" on its row and on its crew while
		// it sat blocked on the person's word.
		a.view.State = appwire.StateWorking
		if live.needsYou() {
			a.view.State = appwire.StateNeedsYou
		}
		a.view.UpdatedAt = b.now()
		view = a.view
	})
	if !ok {
		for range events {
		}
		return
	}
	if a.hosted == nil && person {
		// A person speaking in another window breaks the same automatic-resume
		// streak as a send through this app; a private wake never does.
		b.resetCloseResumes(id)
	}
	// Within this hold the last turn's counts are known; a conversation just
	// opened reads its answers from the transcript, and its live notices
	// began with this hold.
	known := person
	if known {
		b.locked(func() { live.msgBase, live.noteBase = 0, 0 })
	}
	// THE TRANSCRIPT IS READ EVEN WHEN THE LAST TURN'S COUNT IS KNOWN. A
	// factory job's progress lines ("stopped", "write started") are written
	// between turns, under the same person's message, and take answer ids of
	// their own; the last turn's count knows nothing of them. Starting from it
	// alone gave the woken turn's answer the id a progress line already had
	// (both `a2.1` live, the answer `a2.3` once read back), and the desk's
	// upsert dropped the answer. The next free id is the larger of the two.
	if !known {
		msgs := appAnswersUnder(id, transcript, n)
		b.locked(func() {
			notes := 0
			if live.lastN == n {
				msgs, notes = max(msgs, live.lastMsgs), live.lastNotices
			}
			live.msgBase, live.noteBase = msgs, notes
		})
	}
	if a.hosted == nil && elsewhere.said == "" && b.crewPaused(id) {
		// The person paused this member (a hosted chat runs on the org server and
		// is not the app's to stop), and nothing they said opened this
		// turn. The engine holds team traffic for a paused member before a
		// turn starts (internal/session's team_pause.go), so what reaches here
		// is another wake: a background process ending, a task landing. It ends
		// before it does anything. A turn the person's own words opened, from
		// any window, is theirs and runs. The stop is the app's and says so:
		// through the person's door it would be told to the member's manager
		// as work the person had stopped.
		appInterruptFor(live.conn.Conv, session.StopByWorkStopped)
	}
	live.box.Event(appwire.EventAgentChanged, appwire.AgentChanged{Agent: view})
	live.box.Event(appwire.EventTurnStarted, appwire.TurnStarted{Agent: id, Turn: turn})
	if person {
		b.removeOrgQueue(a, elsewhere.clientID)
		live.box.Event(appwire.EventEntryAdded, appwire.EntryAdded{Entry: appwire.Entry{
			ID: appUserEntryID(n), Agent: id, Turn: turn, Kind: appwire.EntryUser, At: b.now(), Text: elsewhere.said, From: elsewhere.from, ClientID: elsewhere.clientID,
			Attachments: appAttachmentsOf(&session.PersonMark{Attachments: elsewhere.attachments}),
		}})
	}
	long := b.watchLong(id, live, turn, b.now())
	b.newTurnCalls(a)
	tails := b.tickTools(a, id, live)
	defer long.Stop()
	defer tails()
	b.pump(a, id, live, turn, n, elsewhere.said, nil, events)
	if a.hosted == nil {
		b.sendQueued(a, live)
	}
}

// appAnswersUnder counts the answers the transcript already holds under the
// person's message n, so a woken turn's answers are named after them rather
// than over them.
func appAnswersUnder(agent, transcript string, n int) int {
	if strings.TrimSpace(transcript) == "" {
		return 0
	}
	items := appRecordItems(session.ReadTranscript(transcript))
	prefix := strings.TrimSuffix(appAnswerEntryID(n, 0), "0")
	answers := 0
	for _, entry := range appEntriesOf(agent, items, time.Time{}, nil) {
		// The next free id is one past the highest taken, never a count: an
		// answer read back hidden (an old runner's steer echo) keeps its id.
		if strings.HasPrefix(entry.ID, prefix) && entry.Msg != nil {
			answers = max(answers, *entry.Msg+1)
		}
	}
	return answers
}

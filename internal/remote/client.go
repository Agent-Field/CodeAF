package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Agent-Field/codeaf/internal/syncwords"
	"github.com/Agent-Field/codeaf/internal/wireauth"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/chatlist"
	"github.com/Agent-Field/codeaf/internal/devname"
	"github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/store"
)

var fallbackClientID atomic.Uint64

// ── THE SURFACE HALF ────────────────────────────────────────────────────────
//
// This file is everything the local half of `codeaf chat --host devbox` needs:
// a [Client] over the ssh process's pipes, and an [Agent] that satisfies
// internal/tui3's own Agent interface so the surface cannot tell the difference.
// The surface calls methods; this turns them into lines; the engine answers.
//
// THREE GOROUTINES AND NO MORE. One writer, serialized by a mutex, because two
// halves of two frames interleaved on one pipe is a stream nobody can decode.
// One reader, which is the ONLY thing that touches the routing maps — and, on a
// client that roams (redial.go), the thing that opens the next pipe as well: a
// reader whose link has died has nothing to read, so it is exactly the goroutine
// that should be redialling. And one pump per open stream, which exists for the
// reason stated on [stream]: the reader must never be the thing that blocks.
//
// EVERY EVENT IS DELIVERED EXACTLY ONCE, and that is the whole correctness
// argument for replay. A returning surface tells the engine how far it got
// ([Hello.Resume]) and the engine sends what came after, but the boundary is
// agreed by two machines over a link that just failed, so the surface must be
// able to survive being sent a little of what it already has. So every stream
// remembers the highest [Frame.Seq] it has actually HANDED TO THE SURFACE, and
// an event whose seq is at or below that is DROPPED rather than delivered —
// because the alternative is a turn's text drawn twice on the screen, which is
// the one failure a person would read as the program having lost its mind.
//
// SEQ ZERO IS NOT A DUPLICATE. Numbering starts at 1 (wire.go says so), so a
// zero means this engine does not number its events at all; those are always
// delivered and never move the cursor. A client must not go quiet because the
// far end declined to count.
//
// EVERY CALL HAS ONE DEADLINE, AND IT IS SHORT BECAUSE OF WHERE IT IS ASKED
// FROM. The surface asks these from its update loop — Model, Usage,
// ContextTokens, Title, and a person's keystroke on a question too — and an
// update loop that blocks is a terminal that has stopped repainting. That is
// true of an act as much as of a getter, which is why an act does not get a
// longer window than a getter and why callclass.go states the measurement that
// settled it. A pipe whose far end died without closing (a laptop that slept, a
// network that went away) would hang there forever, so a call that has waited
// [callDeadline] gives up.
//
// AND GIVING UP IS NOT THE CONNECTION DYING, WHICH IS THE HALF THIS FILE USED
// TO GET WRONG. A deadline that ran out answered with [Client.gone] — "the
// connection to <machine> is gone — run the same command to pick the
// conversation back up" — about a link that was carrying that turn's events at
// that very moment. It buried nothing (only the reader ever calls [Client.bury],
// on a pipe that actually failed), so the sentence was the whole of the damage,
// and it was enough: the surface believed it, and the person read that their
// keystroke had missed an engine that had already applied it. A timeout now says
// [lateCallTail] instead, and [Client.gone] is kept for a pipe that broke.
//
// NO GETTER MEASURES ANYTHING EXTRA. Every getter is one frame out and one
// frame back. [Client.Ping] is the explicit exception: one empty call on the
// surface's five-second clock, never a second call hidden behind a getter. The
// surface asks Model() on frames it repaints, so a measurement there would have
// doubled the cost of drawing a status line.

// callDeadline bounds ordinary calls. Compact and taskWorkspaceCall are
// explicit bounded exceptions for off-reader work that outlives this window.
const callDeadline = 10 * time.Second

// Client is one connection to one engine. It is safe for concurrent use, which
// it has to be: the surface asks synchronous getters from its update loop while
// a turn's events are arriving on the reader.
type Client struct {
	settingError atomic.Pointer[settingResult]
	clientTools  clientToolLink

	savingNotices []string

	// host keeps the typed destination as the fallback until the window chooses
	// its displayed name. Keeping the two apart preserves the connection route.
	host string
	// displayName is atomic because diagnostics can run with mu already held.
	displayName atomic.Pointer[string]
	// conn is the pipe pair, and closing it is what ends the ssh process. A
	// roaming client replaces it with the next one rather than dying with it, so
	// it is read under mu and never cached by anything that outlives a frame.
	conn io.ReadWriteCloser
	// lines is the decoder over the read half, owned by the reader goroutine
	// after the handshake and touched by nothing else. When maxLine is set,
	// bounded replaces it with a line-capped buffered reader.
	lines   *json.Decoder
	bounded *bufio.Reader
	maxLine int

	// welcome is what the engine said at the door, and what the door in
	// cmd/codeaf reads its Options out of.
	mu      sync.Mutex
	welcome Welcome

	// facts is the engine's own account of itself, kept fresh by PUSH and read
	// by every getter a frame or a keystroke asks. It has a lock of its own
	// rather than living under mu because it is read from the update loop on
	// every repaint and mu is held by the reader goroutine's routing — see
	// replica.go for the whole of why this exists.
	facts replica

	// hello is the door's own first frame, kept because a redial has to say it
	// again — the same workspace, the same session, the same model and level
	// (redial.go's [Client.resume] fills the cursors in).
	hello Hello

	// roam is the redial policy, and nil is a client that dies with its pipe.
	// See redial.go for everything it means.
	roam *Roaming
	// reconnecting is true between the link dying and the next one answering,
	// which is the whole of what [Client.LinkNote] reports and the reason a call
	// made in that gap is refused rather than written onto a dead pipe.
	reconnecting bool
	// noteAt is the first moment [Client.LinkNote] may say `reconnecting` for the
	// redial in progress. Zero says it at once; a planned road swap sets it a
	// moment ahead so that a swap which takes milliseconds says nothing.
	noteAt time.Time
	// notice is one sentence the surface should show once — the two facts a
	// redial can discover that a person must not be left to guess at. See
	// [Client.TakeNotice].
	notice string
	// Live saving sentences keep their own queue so either the surface or the
	// closing report can claim them without consuming unrelated redial news.
	liveSavingNotices []string
	// stop is closed by Close, and it is what takes a roaming client out of its
	// backoff without waiting for the timer it is sitting on.
	stop     chan struct{}
	stopOnce sync.Once

	// writeMu serializes frames onto the pipe. It is separate from mu because a
	// write must not be held up by a map lookup and vice versa.
	writeMu sync.Mutex

	// made counts every call this client has PUT ON THE WIRE, and it exists for
	// the perf pins and for nothing else (PERF.md's doctrine: a law about a
	// round trip is a count, never a stopwatch). One atomic add behind a door
	// that already existed is the whole cost.
	made atomic.Uint64

	// seq mints call ids. The engine mints stream ids, so the two spaces never
	// collide even though both are uint64.
	seq atomic.Uint64

	// typing is the hush on the one frame nobody waits for (typing.go), and
	// hinting is whether one of those frames is on the wire right now — the
	// whole of what keeps [Client.notify] off the caller's goroutine without
	// letting goroutines pile up behind a wedged link.
	typing  typingBeat
	hinting atomic.Bool

	// newsHeard is set the first time a "phase" or "lane" frame arrives, and it
	// is half of how [Client.NewsSilent] answers: an engine that has sent one
	// has the news whether or not its welcome said so ([Welcome.News]).
	newsHeard atomic.Bool

	// calls is every call waiting for its result, and streams every open turn.
	// Both are guarded by mu. Observers are independent view subscriptions;
	// their ids belong to this connection and never enter turn replay cursors.
	sideAsks     map[uint64]func(string)
	calls        map[uint64]chan result
	pendingSends map[uint64]Frame
	streams      map[uint64]*stream
	observers    map[uint64]*stream
	replayCursor session.ReplayCursor
	replayOrder  uint64

	// followRefs remembers the receive end of each FollowUp stream against the
	// stream id that carries it ([Agent.UnqueueFollowUp]): the take-back names
	// the stream, and the wire needs the id the local channel stands for. They
	// live on the CLIENT and not on an Agent because [Client.Agent] hands out a
	// fresh Agent per call and the receipt belongs to the stream this
	// connection opened, whoever is holding the Agent today. An entry is added
	// on every FollowUp and removed when its stream ends or a take-back answers
	// either way. A receipt exists only while there could still be words to take.
	followRefs followRefs

	// driver is who holds the keyboard, as the engine last told this surface.
	// It is set from the welcome and moved by every "driver" frame, and it is
	// the ONLY thing on this side that answers the question — a client that
	// worked it out for itself would be a second authority on a fact that can
	// only have one (driver.go).
	driver        Driver
	localSaved    bool
	localSavingID uint64
	// driverWake is closed and replaced whenever [Client.driver] changes, which
	// is how a surface drawing on a frame clock learns that an answer arrived
	// on the wire with no keystroke behind it. It is a channel rather than a
	// callback because the surface's loop is a select and a callback would be
	// the wire calling into a draw.
	driverWake chan struct{}

	// tasks is the surface's standing task lane — the far conversation's rail,
	// arriving unasked. It is ONE at a time and replaced rather than added to
	// (tasklane.go's [Agent.WatchTaskUpdates]), and nil is a surface that draws
	// no tasks or a connection that has ended.
	tasks *stream

	// designs is version 11's harness lane, held on exactly the terms tasks is:
	// one at a time, replaced rather than added to, and nil for a surface that
	// draws no cards or a connection that has ended (clientlanes.go).
	designs *stream

	// titles is the naming lane, held on exactly the terms designs is: one at a
	// time, replaced rather than added to, and nil for a surface that does not
	// draw the conversation's name or a connection that has ended
	// (clientlanes.go).
	titles *stream

	// questions is version 14's questions lane, held on exactly the terms
	// designs is: one at a time, replaced rather than added to, and nil for a
	// surface that draws no questions or a connection that has ended
	// (questionlane.go).
	questions *stream

	// asked is what this surface believes is still open on that lane, kept so
	// [Agent.OpenQuestions] can be answered from memory rather than from a
	// round trip (questionlane.go says why a replica and not a call).
	asked questionsOpen

	// following carries the turns this surface did not start, so the screen can
	// draw one. It is BUFFERED AND DROPS WHEN FULL: the reader goroutine must
	// never block, and a surface that is not draining this is one that does not
	// want it — the events themselves are queued on the stream regardless, and
	// the transcript is the authority on a turn that ended.
	following chan Following
	// passes is the compaction passes asked for outside any turn (passes.go).
	passes chan session.Event

	// dead is the reason this connection stopped, or nil while it is alive.
	// Every method reads it first, so a surface driving a corpse gets an error
	// per call rather than a hang per call. done is closed at the same moment,
	// which is what wakes the calls that were already waiting.
	dead error
	// deadCause lets a name chosen after a broken welcome retain the engine's reason.
	deadCause error
	done      chan struct{}
	// closing says Close was called here, so the EOF the reader is about to see
	// is expected and not worth a sentence about a lost connection.
	closing bool
}

// result is one answered call, as the reader hands it to the waiting caller.
type result struct {
	payload json.RawMessage
	err     error
	// answered says this came back as a FRAME from the far machine — a payload
	// or its own refusal — rather than being made up here when the connection
	// died under a call that was already outstanding ([Client.bury]).
	//
	// IT IS THE DIFFERENCE BETWEEN "IT SAID NO" AND "NOBODY KNOWS", and only
	// this end can see it: both arrive at the caller as an error, and a caller
	// that may ask again has to be able to tell a decision from a silence
	// ([Client.callAnswered]).
	answered bool
}

// ClientOption configures optional client reader behavior before attaching.
type ClientOption func(*Client)

// WithMaxLine caps each inbound newline-delimited frame line to max bytes.
// Zero keeps the default unbounded decoder used for local pipes and sockets.
func WithMaxLine(max int) ClientOption {
	return func(c *Client) {
		c.maxLine = max
	}
}

// SetMaxLine sets the inbound frame line ceiling on c before or across dials.
func (c *Client) SetMaxLine(max int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.maxLine = max
	if c.conn != nil {
		if max > 0 {
			c.bounded = bufio.NewReaderSize(c.conn, max+1)
			c.lines = nil
		} else {
			c.lines = json.NewDecoder(c.conn)
			c.bounded = nil
		}
	}
}

// Dial performs the handshake on an already-open pipe pair and returns the live
// client. It is separate from spawning ssh on purpose: the spawning belongs to
// the door (cmd/codeaf, which owns processes and flags), and a test drives this
// over an io.Pipe with no ssh anywhere.
//
// IT BLOCKS UNTIL THE ENGINE HAS ANSWERED, and that is the whole point of the
// order the door runs things in: the handshake happens while the terminal is
// still the person's, so ssh's own passphrase and host-key questions, and the
// sentence below about a version mismatch, are plain text on a plain screen.
func Dial(conn io.ReadWriteCloser, host string, hello Hello, opts ...ClientOption) (*Client, error) {
	c := newClient(host, hello, opts...)
	if _, err := c.attach(conn); err != nil {
		return nil, err
	}
	go c.read()
	return c, nil
}

// newClient is the empty client both doors build — [Dial] and [Roam] — before
// anything has been said on a pipe.
func newClient(host string, hello Hello, opts ...ClientOption) *Client {
	hello.Version = Version
	hello.LocalSavingReceipts = true
	hello.SyncNoticeWords = true
	// THIS MACHINE'S NAME IS FILLED IN HERE AND NOT AT THE DOOR, so that no
	// door can forget it: --host, --at and every test all reach this one
	// constructor, and a hello without a name is a screen on the far side
	// saying `another window` about a machine in another building. A door that
	// wants to say something else still can — a name already set is kept.
	if strings.TrimSpace(hello.Surface) == "" {
		hello.Surface = MachineName()
	}
	if strings.TrimSpace(hello.ClientID) == "" {
		hello.ClientID = newClientID()
	}
	hello.Encodings = []string{frameEncodingGzip}
	c := &Client{
		clientTools: clientToolLink{owner: rand.Text()},

		host:         strings.TrimSpace(host),
		hello:        hello,
		calls:        map[uint64]chan result{},
		pendingSends: map[uint64]Frame{},
		streams:      map[uint64]*stream{},
		done:         make(chan struct{}),
		stop:         make(chan struct{}),

		driver:     Driver{Yours: true},
		driverWake: make(chan struct{}),
		following:  make(chan Following, followingRoom),
		passes:     make(chan session.Event, passRoom),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// newClientID gives one surface a stable identity to carry through every
// redial. It is not an authorization token; it only lets the engine tell a
// returning window from another window using the same machine label.
func newClientID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err == nil {
		return hex.EncodeToString(raw)
	}
	// A failed system random source must not make the connection unusable. The
	// clock and process-local sequence still distinguish the clients this
	// process creates, which is enough for the in-memory room's live identity.
	return fmt.Sprintf("%x-%x", time.Now().UnixNano(), fallbackClientID.Add(1))
}

// attach says hello on one pipe and reads the welcome back. It is the handshake
// for BOTH doors: the first one and every redial, because a returning surface
// says exactly what an arriving one says plus how far it got.
//
// It runs before the reader goroutine exists — on [Dial]'s caller, and on the
// reader itself once it has stopped reading — so it decodes that one frame
// itself and nothing races it for the pipe.
func (c *Client) attach(conn io.ReadWriteCloser) (Welcome, error) {
	hello := c.helloNow()
	payload, err := json.Marshal(hello)
	if err != nil {
		return Welcome{}, err
	}
	c.mu.Lock()
	c.conn = conn
	if c.maxLine > 0 {
		c.bounded = bufio.NewReaderSize(conn, c.maxLine+1)
		c.lines = nil
	} else {
		c.lines = json.NewDecoder(conn)
		c.bounded = nil
	}
	c.mu.Unlock()

	if err := c.write(Frame{Kind: "hello", Payload: payload}); err != nil {
		return Welcome{}, c.gone(err)
	}
	var frame Frame
	if err := c.readFrame(&frame); err != nil {
		return Welcome{}, c.gone(err)
	}
	switch frame.Kind {
	case "welcome":
	case "fatal":
		// A REFUSAL THE FAR END MADE IS CARRIED AS ONE, which is what
		// [spokenError] is for: the door prints the reason unchanged, and a
		// redial that meets it stops trying rather than spending its whole
		// window rediscovering the same no (redial.go).
		return Welcome{}, spokenError{reason: callingProgramMismatch(strings.TrimSpace(frame.Error))}
	default:
		return Welcome{}, fmt.Errorf("%s answered with a %q where a welcome belongs", c.where(), frame.Kind)
	}
	var welcome Welcome
	if err := json.Unmarshal(frame.Payload, &welcome); err != nil {
		return Welcome{}, err
	}
	// THE REFUSAL IS AT THE DOOR, which is what wire.go's Version says. Two
	// builds that might disagree about a frame must not find that out three
	// turns into a conversation, and the sentence names the fix — one machine
	// has an older codeaf on it, and the person knows which machine is which.
	if welcome.Version != Version {
		return Welcome{}, spokenError{reason: wireMismatchSentence(c.where(), welcome.Version, Version, welcome.Build)}
	}
	if welcome.Encoding != "" && welcome.Encoding != frameEncodingGzip {
		return Welcome{}, spokenError{reason: fmt.Sprintf("%s selected a frame encoding this build cannot read", c.where())}
	}
	c.mu.Lock()
	first := c.welcome.Version == 0
	replaced := !first && c.welcome.Persistent && welcome.Persistent &&
		c.welcome.SessionInstance != "" && welcome.SessionInstance != "" &&
		c.welcome.SessionInstance != welcome.SessionInstance
	c.welcome = welcome
	c.mu.Unlock()
	// A persistent host can restart without changing the transcript. Reset its
	// stream namespace before following any live turn in the new welcome; its
	// first reply may reuse an ID whose old channel is already closed.
	if replaced {
		if c.forgetStreams("the engine restarted, so the previous answer stopped; ask again to continue") {
			c.note("the engine restarted; the previous answer stopped")
		}
	}
	// THE FIRST WELCOME AND THE STREAM ARE TWO ROADS FOR THE SAME QUESTION.
	// The surface draws Held separately; suppress its copies in the initial
	// replay without skipping the other events or losing the stream cursor.
	// A redial keeps the existing surface and does not redraw Held, so its
	// newly missed questions must still arrive through the replay.
	if first {
		for _, question := range welcome.Held {
			if key, ok := heldKeyOf(question.Event.Event); ok && question.Stream != 0 {
				stream := c.stream(question.Stream)
				stream.mu.Lock()
				if stream.inWelcome == nil {
					stream.inWelcome = make(map[heldKey]struct{})
				}
				stream.inWelcome[key] = struct{}{}
				stream.mu.Unlock()
			}
		}
	}
	// A TURN ALREADY RUNNING WHEN THIS SURFACE ARRIVED IS ONE IT DID NOT START
	// EITHER, and it reaches the screen by the same road. It carries no sentence:
	// the message that opened it is in the journal, which this surface reads on
	// its way in ([Turn.Said] states which of the two moments needs one).
	if !first && c.hasReplayBoundary() {
		c.follows(Following{Replay: true})
	} else if welcome.Live != 0 {
		c.followStream(welcome.Live, "")
	}
	// The welcome's word on the keyboard is a driver frame by another road, and
	// it goes through the same door so that a redial that came back as a watcher
	// wakes the surface exactly as a live hand-over would.
	c.drives(welcome.Driver)
	// THE FIRST FRAME IS DRAWN FROM MEMORY. The welcome carries the fact set, so
	// a surface that has only just arrived already knows the model, the name,
	// what has been spent and what the conversation weighs — and a redial fills
	// it again, which is how a replica that went stale behind a dead link comes
	// back current without anybody asking a question (replica.go).
	c.facts.fill(welcome.Facts)
	return welcome, nil
}

// helloNow is the hello as it should be said RIGHT NOW: the door's own, plus the
// session this client is actually in and how far it got on every stream still
// open. On the first dial there is nothing open and nothing has been swapped, so
// it is the door's hello unchanged.
func (c *Client) helloNow() Hello {
	c.mu.Lock()
	hello := c.hello
	open := c.welcome.SessionFile
	hello.SessionInstance = c.welcome.SessionInstance
	c.mu.Unlock()
	// The session file the engine last told us about beats the one the door
	// asked for: /new and /resume both move it, and a redial that asked for the
	// launch's file would reopen the conversation the person left behind.
	//
	// AND IT IS ALSO HOW THIS SURFACE KNOWS IT HAS BEEN HERE BEFORE. A welcome
	// already in hand is exactly "I have attached to this conversation once",
	// which is what [Hello.Back] means: do not move the keyboard onto me, I am
	// a link coming back and not a person arriving.
	if strings.TrimSpace(open) != "" {
		hello.Session = open
		hello.Back = true
		// AND A LINK COMING BACK NEVER MINTS A SECOND CONVERSATION. [Hello.New]
		// is an intention a surface has exactly once — when it opened this tab —
		// and a redial that repeated it would answer a dropped wifi with another
		// empty conversation on the engine's disk while the one this window is
		// drawing went on running without a reader.
		hello.New = false
	}
	if cursors := c.cursors(); len(cursors) > 0 {
		hello.Resume = cursors
	}
	return hello
}

// cursors is how far this surface got on every stream still open, which is the
// only thing an engine needs to send the gap and not the conversation.
func (c *Client) cursors() []StreamCursor {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []StreamCursor
	for id, s := range c.streams {
		if seen, open := s.cursor(); open {
			out = append(out, StreamCursor{Stream: id, Seq: seen})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Stream < out[j].Stream })
	return out
}

// Welcome is what the engine said at the door: the workspace it resolved, the
// session file it opened, and whether it found that file or made it.
func (c *Client) Welcome() Welcome {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.welcome
}

// Host is the ssh destination this client dialled.
func (c *Client) Host() string { return c.host }

// SetDisplayName keeps connection messages on the name selected for the window.
func (c *Client) SetDisplayName(name string) {
	name = devname.Shown(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.displayName.Store(&name)
	if c.dead != nil && !c.closing {
		c.dead = c.gone(c.deadCause)
	}
}

// Attached is how many OTHER surfaces are on this session, as the engine
// counted them at the door.
//
// IT IS A FACT A PERSON MUST BE ABLE TO LEARN. Two windows on one conversation
// — two people, or one person and their own forgotten laptop — is a thing that
// changes what typing into it means, and a screen that hid it would be the one
// place codeaf kept a secret about who is in the room. Zero draws nothing, by
// the emptiness law.
func (c *Client) Attached() int { return c.Welcome().Attached }

// Held is the questions this session raised while nobody was attached, as they
// arrived in the welcome. They are already here on the first frame a returning
// surface draws — see [HeldQuestion] for why they waited rather than expired.
func (c *Client) Held() []HeldQuestion { return c.Welcome().Held }

// Live is the turn that was already running when this surface arrived, and the
// channel its events come out of. It answers zero and nil when the session was
// idle, which is the ordinary case.
//
// THE CHANNEL IS THE SAME KIND OF CHANNEL A SUBMIT ANSWERS WITH, on purpose: a
// surface that reattaches mid-turn should draw that turn with the code that
// draws every turn, and the only thing it lacks is the [StreamRef] it would
// have got from opening it. This hands that back.
func (c *Client) Live() (uint64, <-chan session.Event) {
	id := c.Welcome().Live
	if id == 0 {
		return 0, nil
	}
	return id, c.stream(id).events()
}

// CallsMade is how many calls this client has put on the wire since it was
// dialled, and it is here for ONE reason: the laws that say a frame and a
// pointer cost nothing on the far machine are counts of round trips, and
// PERF.md's doctrine forbids proving such a thing with a clock. It counts calls
// and never stream frames, because a turn's events are the work a person asked
// for and the getters are the work nobody did.
func (c *Client) CallsMade() uint64 { return c.made.Load() }

// followingRoom is how many unclaimed turns this client will hold for a surface
// that has not asked for them yet. A conversation runs one turn at a time, so
// anything past a couple is a surface that has stopped reading.
const followingRoom = 8

// Following is a turn this surface did not start: the sentence that opened it,
// where the engine sent one, and the channel its events arrive on.
//
// THE CHANNEL IS THE SAME KIND OF CHANNEL A SUBMIT ANSWERS WITH, on purpose and
// for [Client.Live]'s reason: a window watching somebody else's turn should draw
// it with the code that draws every turn, and the only thing it lacks is the
// [StreamRef] it would have got from opening it.
type Following struct {
	Attachments           []session.MessageAttachment
	From, ClientID, Error string
	Replay                bool
	Covered               func() bool
	// Said is the message that opened the turn, empty when the transcript
	// already has it — see [Turn.Said].
	Said string
	// Events is that turn, arriving.
	Events <-chan session.Event
}

// Follow is the turns started by some other window on this conversation.
//
// IT IS WHAT MAKES A SECOND WINDOW A WINDOW AND NOT A DEAD FRAME. A surface that
// is not holding the keyboard is still watching the work, and the work is a turn
// somebody started somewhere else.
func (c *Client) Follow() <-chan Following { return c.following }

// follows offers one turn to whoever is watching, and drops it when nobody is
// keeping up. See [Client.following] for why dropping is the right failure.
func (c *Client) follows(turn Following) {
	select {
	case c.following <- turn:
	default:
	}
}

// Driver is who holds the keyboard on this conversation right now, as the
// engine last said. It answers from memory with nothing on the wire behind it,
// because the surface asks it on the draw path (internal/tui3's watcher line).
//
// A CLIENT WITH NO ENGINE BEHIND IT YET SAYS `Yours`. That is the honest
// default for the one instant it covers — before the first welcome there is no
// room to be a watcher in — and every road after it is an answer the engine
// gave.
func (c *Client) Driver() Driver {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.driver
}

// DriverChanged is closed the next time the answer to [Client.Driver] moves.
//
// IT IS HOW A HAND-OVER REACHES A SCREEN WITH NOBODY TOUCHING THE KEYBOARD. The
// other machine took the keyboard; nothing happened on this one; and the surface
// still has to stop drawing a composer this instant. So the wait is a channel
// the surface can sit in a select on, replaced rather than reused so a waiter
// that arrives late gets the NEXT change and never a stale one.
func (c *Client) DriverChanged() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.driverWake
}

// drives records who the engine says is driving and wakes whoever is waiting on
// it. An answer that did not change wakes nobody — a surface repainting on every
// restatement of the same fact would be a terminal blinking at a frame nobody
// sent.
func (c *Client) drives(note Driver) {
	c.mu.Lock()
	if c.driver == note {
		c.mu.Unlock()
		return
	}
	c.driver = note
	// The waiters are woken by the CLOSE of the channel they are holding, and
	// the next ones wait on a fresh one. A channel that was sent on instead
	// would wake exactly one waiter, and there is no rule saying only one thing
	// ever watches this.
	woken := c.driverWake
	c.driverWake = make(chan struct{})
	c.mu.Unlock()
	close(woken)
}

// Take asks for the keyboard. It is one round trip and it does not refuse —
// see [MethodTake] for why a person pressing enter on their own work is not a
// thing the engine weighs.
func (c *Client) Take() error {
	payload, err := c.call(nil, MethodTake, nil)
	if err != nil {
		return err
	}
	// The answer is the ENGINE'S word on who drives now, taken from the call
	// this surface made rather than raced against the frame the rest of the room
	// gets. A client that set the field itself would be the second authority
	// this whole lane exists to avoid.
	var note Driver
	if err := json.Unmarshal(payload, &note); err != nil {
		return err
	}
	c.drives(note)
	return nil
}

// Ping measures one empty call to the engine and back.
//
// THE CLOCK STAYS ON THIS MACHINE. Two hosts need not agree about the time,
// while the elapsed time around one call is exactly the path a keystroke and
// its answer use. A reconnecting client refuses before [Client.call], so the
// gentle meter on the surface never adds traffic to a link already trying to
// find its way back.
func (c *Client) Ping() (time.Duration, error) {
	c.mu.Lock()
	if c.reconnecting {
		reason := c.roamingRefusal()
		c.mu.Unlock()
		return 0, errors.New(reason)
	}
	if c.dead != nil {
		dead := c.dead
		c.mu.Unlock()
		return 0, dead
	}
	c.mu.Unlock()

	started := time.Now()
	if _, err := c.call(nil, MethodPing, nil); err != nil {
		return 0, err
	}
	return time.Since(started), nil
}

// LinkNote is the quiet true sentence about the connection right now, and the
// empty string whenever there is nothing to say — which is almost always, and
// is what the emptiness law asks a status line to draw as nothing at all.
//
// THE LOUD SENTENCE IS NOT THIS ONE. A link that has merely dropped is being
// redialled and says `reconnecting to devbox…`; the sentence about a connection
// that is gone belongs to a client that has stopped trying, and [Client.Err] is
// where that one lives.
func (c *Client) LinkNote() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dead != nil || !c.reconnecting || time.Now().Before(c.noteAt) {
		return ""
	}
	return c.roamingNote()
}

// TakeNotice is one sentence the surface should show once and then forget, and
// the empty string when there is none. IT DRAINS: the sentence is a piece of
// news about something that just happened to this connection, not a condition
// that stays true, so a second reading answers nothing.
//
// Redial news and live saving sentences share this display door. Taking a live
// sentence here removes it from the closing report's ownership at the same time.
func (c *Client) TakeNotice() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	lines := c.liveSavingNotices
	if c.notice != "" {
		lines = append([]string{c.notice}, lines...)
	}
	c.notice = ""
	c.liveSavingNotices = nil
	return strings.Join(lines, " — ")
}

// note puts one sentence where [Client.TakeNotice] will find it. Two notices
// before anybody reads are joined rather than dropped: both are news, and a
// person who was away for both should be told both.
func (c *Client) note(sentence string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.notice == "" {
		c.notice = sentence
		return
	}
	c.notice += " — " + sentence
}

func (c *Client) noteSaving(sentence string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.liveSavingNotices = append(c.liveSavingNotices, sentence)
}

// Close ends the connection, which ends the ssh process. It is NOT what the
// surface's /new and /resume call — see [Agent.Close], which flushes the remote
// session file and leaves the connection standing.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return nil
	}
	c.closing = true
	conn := c.conn
	c.mu.Unlock()
	c.endClientToolCalls()
	// A CLOSE ENDS THE ROAMING TOO, and it has to end it now rather than at the
	// end of whatever backoff the redial loop is sitting in: the person quit,
	// and a client that went on dialling a machine nobody is watching would be
	// an ssh process spawned after the terminal was given back.
	c.stopOnce.Do(func() { close(c.stop) })
	if conn == nil {
		return nil
	}
	return conn.Close()
}

// stopped says Close has been called, which is the one answer that outranks
// every reason to keep trying.
func (c *Client) stopped() bool {
	select {
	case <-c.stop:
		return true
	default:
		return false
	}
}

// Err is why this connection stopped, or nil while it is alive.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dead
}

// where uses the window's selected name, falling back to its destination
// until the serving computer has supplied a name.
func (c *Client) where() string {
	if name := c.displayName.Load(); name != nil && *name != "" {
		return *name
	}
	if c.host == "" {
		return "the engine"
	}
	return c.host
}

// SendRefusal reports only an already known broken link, without a wire call.
// The composer asks before spending a draft, so a refused Enter keeps its words.
func (c *Client) SendRefusal() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dead != nil {
		name := c.where()
		if c.welcome.Machine != "" {
			name = devname.Shown(c.welcome.Machine)
		}
		return fmt.Sprintf("not sent — the connection to %s is gone; your words are still in the box. Run the same command to pick the conversation back up", name)
	}
	if c.reconnecting {
		return fmt.Sprintf("not sent — still reconnecting to %s; enter sends it once the link is back", c.where())
	}
	return ""
}

// gone is THE HONEST SENTENCE, and it is one sentence in one place so that
// every road to a dead connection says the same thing.
//
// It says what happened in the person's own terms — the machine has a name, and
// "the connection" is a thing they can picture — and then it says the ONE thing
// they can do about it, which is to run the command again. That is not advice
// dressed up: the engine journals every turn as it happens, so the conversation
// they were having is on the far machine's disk and the same command opens it
// again. A sentence that only reported the failure would leave a person
// wondering whether their work survived.
func (c *Client) gone(cause error) error {
	// A view the far end ended on purpose already has its one true sentence,
	// and "run the same command" would be wrong advice for it: the same command
	// asks the same computer, which has just said no.
	if reason, ended := endedByFarEnd(cause); ended {
		return errors.New(chatlist.LiveSaid(reason, c.where()))
	}
	sentence := fmt.Sprintf("the connection to %s is gone — run the same command to pick the conversation back up", c.where())
	// A cause worth repeating is one the FAR END chose to say (a "fatal" frame's
	// reason). Transport errors are not: "read |0: file already closed" tells a
	// person nothing they can act on, and this file is not a place to teach them
	// what a pipe is.
	var spoken spokenError
	if errors.As(cause, &spoken) && strings.TrimSpace(spoken.reason) != "" {
		return fmt.Errorf("%s (%s)", sentence, strings.TrimSpace(spoken.reason))
	}
	return errors.New(sentence)
}

// spokenError is a reason the ENGINE gave, as opposed to one the transport did.
// See [Client.gone] for why the two are told apart.
type spokenError struct{ reason string }

func (e spokenError) Error() string { return e.reason }

// RefusalSentence gives a handshake's spoken refusal without transport details.
func RefusalSentence(err error) (string, bool) {
	var refused spokenError
	if errors.As(err, &refused) {
		return refused.reason, true
	}
	return "", false
}

// write puts one frame on the wire, whole, under the writer's lock. The pipe is
// read fresh every time because a roaming client replaces it, and a writer
// holding the one it was born with would be writing into a link that is gone.
func (c *Client) write(frame Frame) error {
	line, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return errors.New("no link")
	}
	_, err = conn.Write(line)
	if err != nil {
		return err
	}
	return flushFrame(conn)
}

// readFrame decodes and expands one inbound frame from the active link. When
// maxLine is zero it uses the unbounded json.Decoder; when maxLine is positive
// it reads a single newline-delimited line from the bounded bufio.Reader so an
// oversized line never allocates past maxLine+1 bytes.
func (c *Client) readFrame(frame *Frame) error {
	c.mu.Lock()
	lines := c.lines
	bounded := c.bounded
	maxLine := c.maxLine
	c.mu.Unlock()

	if maxLine <= 0 {
		if err := lines.Decode(frame); err != nil {
			return err
		}
		if err := expandFrame(frame); err != nil {
			return buriedError{err}
		}
		return nil
	}

	raw, err := bounded.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return c.tooLargeError()
	}
	if err != nil {
		if errors.Is(err, io.EOF) && len(raw) > 0 {
			if len(raw) > maxLine {
				return c.tooLargeError()
			}
		} else {
			return err
		}
	}
	raw = bytes.TrimSuffix(raw, []byte{'\n'})
	raw = bytes.TrimSuffix(raw, []byte{'\r'})
	if len(raw) > maxLine {
		return c.tooLargeError()
	}
	if err := json.Unmarshal(raw, frame); err != nil {
		return err
	}
	if err := expandFrameCap(frame, maxLine); err != nil {
		if errors.Is(err, errExpandedFrameTooLarge) {
			return c.tooLargeError()
		}
		return buriedError{err}
	}
	return nil
}

// buriedError marks a frame that arrived whole but could not be expanded. The
// link is fine and the stream is not, so the client is buried with the cause
// rather than treated as a dropped link that a roaming client would redial.
type buriedError struct{ err error }

func (e buriedError) Error() string { return e.err.Error() }
func (e buriedError) Unwrap() error { return e.err }

func (c *Client) tooLargeError() error {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	return spokenError{reason: fmt.Sprintf("%s sent a message too large to read", c.where())}
}

// read is the reader goroutine: the only thing that decodes frames, and the
// only thing that writes to the routing maps.
func (c *Client) read() {
	for {
		var frame Frame
		if err := c.readFrame(&frame); err != nil {
			var spoken spokenError
			if errors.As(err, &spoken) {
				c.bury(err)
				return
			}
			var buried buriedError
			if errors.As(err, &buried) {
				c.bury(buried.err)
				return
			}
			// The link under this reader stopped. On a roaming client that is a
			// pause and not an ending, so [Client.lost] is what decides which of
			// the two this was, and it comes back true holding a live pipe.
			if c.lost(err) {
				continue
			}
			return
		}
		switch frame.Kind {
		case clientToolCallKind, clientToolEndedKind:
			c.clientToolFrame(frame)
		case "observed", "observerClosed":
			c.observerFrame(frame)
		case "sideAskDelta":
			c.sideAskDelta(frame)
		case "localSaved":
			c.mu.Lock()
			if c.welcome.LocalSavingReceipts && frame.ID == c.localSavingID {
				c.localSaved = true
			}
			c.mu.Unlock()
		case "result":
			c.deliver(frame)
		case "event":
			c.stream(frame.ID).push(frame.Seq, frame.Payload)
		case "gap":
			c.gapFrame(frame)
		case "closed":
			c.stream(frame.ID).finish()
		case "turn":
			var turn Turn
			if err := json.Unmarshal(frame.Payload, &turn); err == nil {
				if turn.Error != "" {
					c.follows(Following{Said: turn.Said, From: turn.From, ClientID: turn.ClientID, Error: turn.Error})
				} else if turn.Stream != 0 {
					c.followTurn(turn)
				}
			}
		case "driver":
			var note Driver
			if err := json.Unmarshal(frame.Payload, &note); err == nil {
				c.drives(note)
			}
		case string(laneTitle):
			c.titleFrame(frame.Payload)
		case string(laneQuestion):
			// One event off the questions lane: a question raised, withdrawn or
			// answered, whole. The replica is moved on THIS goroutine, before
			// the surface is handed the event, so [Agent.OpenQuestions] and the
			// block a person is looking at can never disagree about what is
			// still open (questionlane.go).
			c.questionFrame(frame.Payload)
		case string(laneDesign):
			// One event off the harness lane: a design card, a subharness intake
			// card, or a note about one. Queued for the surface's loop for the
			// reason a task frame is — the surface DRAWS them — and a lane nobody
			// is holding drops its frames (clientlanes.go).
			c.laneFrame(laneName(frame.Kind), frame.Payload)
		case "task":
			// One task update off the far conversation's standing lane — a node
			// admitted, running, or come home. It is the one push that is NOT
			// taken on the reader goroutine's own terms: the surface draws rows
			// from it, so it is queued onto the lane and drained by the surface's
			// loop, exactly as a turn's events are (tasklane.go).
			c.taskFrame(frame.Payload)
		case "moved":
			// ANOTHER WINDOW HAS OPENED THIS CONVERSATION and this one is being
			// told so it can step back (driver.go's [Session.tellMoved]). It is
			// turned into an event on the standing task lane rather than given a
			// lane of its own, for the reason [session.EventMoved] states: that
			// lane is the one subscription which outlives every turn, and a move
			// happens most often in the middle of one.
			c.movedFrame(frame.Payload)
		case "phase":
			// WHAT THE TURN IN FLIGHT IS DOING RIGHT NOW — connecting, waiting
			// for the first word, thinking, writing, paced, switching — and how
			// fast the machine answering is writing. It is handed to this
			// process's own phase desk so the surface's registered reader fires
			// exactly as it does for a turn measured in this process (news.go).
			c.phaseFrame(frame.Payload)
		case "lane":
			// AND WHICH MACHINE ANSWERED, once one has. It is the sighting the
			// `via <machine>` rider on the seam and the `served` row in
			// /status are drawn from, and neither had anything to draw from on
			// a conversation whose engine is another process (news.go).
			c.laneNewsFrame(frame.Payload)
		case passFrameKind:
			// A pass somebody asked for outside any turn (passes.go).
			c.passFrame(frame.Payload)
		case "facts":
			// The engine stating something nobody asked for. It is taken on the
			// reader goroutine before the surface is notified of a changed name.
			// Reading the replica never waits for the update loop to catch up.
			c.factsFrame(frame.Payload)
		case "notice":
			var line string
			if json.Unmarshal(frame.Payload, &line) == nil && line != "" {
				c.noteSaving(line)
			}
		case "fatal":
			c.bury(spokenError{reason: frame.Error})
			return
		default:
			// A frame kind this build does not know is IGNORED rather than
			// fatal. The envelope is the contract (wire.go says so) and a newer
			// engine adding a kind must not take the conversation down; the
			// frames this build does understand still arrive.
		}
	}
}

// deliver routes one result to the call waiting for it.
func (c *Client) deliver(frame Frame) {
	if frame.LocalSaved {
		c.mu.Lock()
		if c.welcome.LocalSavingReceipts && frame.ID == c.localSavingID {
			c.localSaved = true
		}
		c.mu.Unlock()
	}

	c.mu.Lock()
	waiting, ok := c.calls[frame.ID]
	delete(c.calls, frame.ID)
	delete(c.pendingSends, frame.ID)
	c.mu.Unlock()
	if !ok {
		// A result for a call that has already given up (its deadline passed).
		// Dropping it is right: the caller has been told this call was late and
		// nobody is holding the other end of that channel. Arriving at all is
		// the evidence that the sentence was the honest one — the far end was
		// working the whole time, which is why it no longer says the connection
		// has gone ([Client.late]).
		return
	}
	if len(frame.SavingNotices) > 0 {
		c.keepSavingNotices(frame.SavingNotices)
	}
	if frame.Error != "" {
		var err error = errors.New(frame.Error)
		// Resident context errors can arrive before the caller's own context
		// ends. Restore their identity before applying typed refusals or saving errors.
		switch frame.Error {
		case context.DeadlineExceeded.Error():
			err = context.DeadlineExceeded
		case context.Canceled.Error():
			err = context.Canceled
		}
		if frame.WorkRefusal != nil {
			frame.WorkRefusal.Line = frame.Error
			err = frame.WorkRefusal
		}
		if c.Welcome().LocalSavingReceipts && frame.SyncPending && frame.LocalSaved {
			if frame.StorageOff {
				err = errors.Join(wireauth.ErrStorageOff, err)
			}
			err = syncwords.UploadFailure(err)
		}
		if frame.UnsavedTranscript != "" {
			err = session.SavingError(frame.UnsavedTranscript, err)
		}
		waiting <- result{err: err, answered: true}
		return
	}
	waiting <- result{payload: frame.Payload, answered: true}
}

// stream is the open turn with this id, created on first sight.
//
// It is GET-OR-CREATE because two goroutines can reach for the same stream and
// the order is not fixed: the reader sees the first "event" frame, and the
// caller of Submit sees the [StreamRef] in its result. Both roads end in the
// same object, and whichever arrives first builds it.
func (c *Client) stream(id uint64) *stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.streamLocked(id)
}

func (c *Client) streamLocked(id uint64) *stream {
	if s, ok := c.streams[id]; ok {
		return s
	}
	s := newStream()
	c.streams[id] = s
	return s
}

// bury marks the connection dead and fails everything that was waiting on it.
//
// EVERY OUTSTANDING CALL FAILS AND EVERY OPEN STREAM CLOSES. A turn whose events
// stopped arriving is a turn that ended, as far as the screen is concerned, and
// a channel left open would leave the surface spinning on a turn nobody is
// running.
func (c *Client) bury(cause error) {
	c.endClientToolCalls()
	c.closeObservers()
	c.mu.Lock()
	if c.dead != nil {
		c.mu.Unlock()
		return
	}
	c.deadCause = cause
	if c.closing {
		// We closed the pipe ourselves, so the EOF is the sound of the door
		// shutting. It is still a dead client — nothing may be called on it —
		// but it is not a lost connection.
		c.dead = errors.New("this connection is closed")
	} else {
		c.dead = c.gone(cause)
	}
	c.reconnecting = false
	dead := c.dead
	calls, streams := c.calls, c.streams
	c.calls, c.streams = map[uint64]chan result{}, map[uint64]*stream{}
	c.pendingSends = map[uint64]Frame{}
	// AND THE TAKE-BACK'S RECEIPTS GO WITH THEM: a stream id from the
	// connection that just died names nothing on the one that follows, and a
	// stale receipt would match a queued message it was never handed
	// ([Agent.UnqueueFollowUp]).
	c.followRefs.forget()
	// AND THE KEYBOARD COMES BACK TO A SURFACE WHOSE CONNECTION DIED. There is
	// no room left to be a watcher in, the screen is about to say the connection
	// is gone, and a composer replaced by a line about another machine would be
	// a second, wronger sentence in front of the first. Whoever was waiting on
	// the change is woken so the frame that says it is drawn now.
	c.driver = Driver{Yours: true}
	woken := c.driverWake
	c.driverWake = make(chan struct{})
	close(c.done)
	c.mu.Unlock()
	// Nothing is roaming any more either: this is the end, and a backoff still
	// counting down behind it would dial a machine whose conversation has
	// already been declared gone on the screen.
	c.stopOnce.Do(func() { close(c.stop) })
	close(woken)

	for _, waiting := range calls {
		waiting <- result{err: dead}
	}
	for _, s := range streams {
		// The turn is told WHY it stopped, on the stream, before the stream
		// closes: the surface draws session.EventError as the turn's failure and
		// would otherwise show a turn that simply stopped mid-sentence.
		s.fail(dead)
		s.finish()
	}
	// AND THE RAIL'S LANE ENDS WITHOUT AN ERROR EVENT ON IT. A task lane is not
	// a turn: nothing on it is mid-sentence, the rows it drew are still true of
	// the far machine, and the one sentence about a connection that died belongs
	// to the connection and is already being drawn. So it simply closes, and the
	// surface reads that as the lane it no longer has (tasklane.go).
	c.buryTasks()
	c.buryLanes()
}

// call is one round trip: a frame out, a result back, or the class's deadline.
func (c *Client) call(ctx context.Context, method string, args any) (json.RawMessage, error) {
	return c.callWithin(ctx, method, args, callDeadline)
}

// notify is a frame with NOBODY WAITING FOR IT: it is written and forgotten,
// and the engine's answer is dropped by [Client.deliver] the way it drops the
// answer to any call that has given up.
//
// IT IS THE SHAPE FOR A HINT AND NOT FOR AN INSTRUCTION, and the difference is
// worth stating because everything else on this wire is a round trip on
// purpose. A call that is answered is how one end learns that the other end
// agreed; a hint has nothing to agree to. [MethodTyping] is the whole of it
// today — somebody is writing, which is true whether the engine acts on it or
// not — and a door that needs to know it was heard must use [Client.call].
//
// AND IT NEVER BLOCKS THE CALLER, WHICH IS A LAW AND NOT AN ASPIRATION. [Client.write]
// holds the writer's lock across a `Write` and a flush, and over `--host` that pipe is an
// ssh process's stdin — so writing here would put a blocking socket write on whatever
// goroutine sent the hint. The one caller is a keystroke, on internal/tui3's update loop,
// which is the goroutine that draws: a wedged-but-not-dead link would stop the terminal
// echoing what the person types. That is the defect family this wave exists to remove, and
// it is not being reintroduced one layer down.
//
// SO THE WRITE HAPPENS ON A GOROUTINE, AND AT MOST ONE IS EVER IN FLIGHT. A
// hint is free to lose — the person will send another with their next character
// — so a second one arriving while the first is still on the wire is DROPPED
// rather than queued. That is what keeps this unbounded in neither goroutines
// nor memory while [orderedLane], whose frames are not free to lose, is
// unbounded in the one and bounded by the far end's patience in the other.
// [TestEveryNotifiedMethodOwesNobodyAnOrder] is the law that keeps a call which
// DOES need an answer off this road.
func (c *Client) notify(method string, args any) {
	var payload json.RawMessage
	if args != nil {
		encoded, err := json.Marshal(args)
		if err != nil {
			return
		}
		payload = encoded
	}
	c.mu.Lock()
	unusable := c.dead != nil || c.reconnecting
	c.mu.Unlock()
	if unusable {
		return
	}
	// A hint already on the wire is a hint this one has nothing to add to.
	if !c.hinting.CompareAndSwap(false, true) {
		return
	}
	frame := Frame{Kind: "call", ID: c.seq.Add(1), Method: method, Payload: payload}
	go func() {
		defer c.hinting.Store(false)
		_ = c.write(frame)
	}()
}

func (c *Client) callWithin(ctx context.Context, method string, args any, deadline time.Duration) (json.RawMessage, error) {
	payload, _, err := c.callAnswered(ctx, method, args, deadline)
	return payload, err
}

// callAnswered is [Client.callWithin] with the one fact a caller that may ASK
// AGAIN cannot do without: whether the engine answered this call at all.
//
// THE TWO FAILURES ARE NOT THE SAME FAILURE. A refusal came back from the far
// machine — it read the call, decided, and said so — and repeating it sends the
// same words at the same closed door. A link that died, a deadline that ran
// out, a write onto a pipe that had already gone: those are calls whose fate
// nobody here knows, and the work behind them may be entirely done. Only the
// caller can decide what to do about the second kind, and it cannot decide
// anything while the two arrive as one error (internal/session's
// [session.ErrSendUnanswered] is what a surface reads that difference through).
func (c *Client) callAnswered(ctx context.Context, method string, args any, deadline time.Duration) (json.RawMessage, bool, error) {
	var payload json.RawMessage
	if args != nil {
		encoded, err := json.Marshal(args)
		if err != nil {
			// Nothing was written, so nothing crossed: this one IS decided here.
			return nil, true, err
		}
		payload = encoded
	}
	id := c.seq.Add(1)
	if method == MethodClose || method == MethodDetach {
		c.mu.Lock()
		c.localSavingID = id
		c.localSaved = false
		c.mu.Unlock()
	}
	waiting := make(chan result, 1)

	c.mu.Lock()
	if c.dead != nil {
		dead := c.dead
		c.mu.Unlock()
		// Nothing was written onto a connection that is already gone, so this
		// call's own fate is not in doubt: it did not happen.
		return nil, true, dead
	}
	// A CALL MADE IN THE GAP IS REFUSED, NOT QUEUED. There is no pipe to write
	// it onto, and holding it until one exists would turn a keystroke into a
	// thing that hangs for as long as the redialling takes. The refusal says
	// what is happening and that it is worth trying again, which is the truth:
	// every getter on this client is asked again on the next frame, and a
	// message the person typed is still in the composer.
	if c.reconnecting {
		c.mu.Unlock()
		// Refused rather than queued, so nothing crossed and this one is decided.
		return nil, true, errors.New(c.roamingRefusal())
	}
	c.calls[id] = waiting
	frame := Frame{Kind: "call", ID: id, Method: method, Payload: payload}
	if hasRepeatClientID(method, payload) {
		if c.pendingSends == nil {
			c.pendingSends = map[uint64]Frame{}
		}
		c.pendingSends[id] = frame
	}
	c.mu.Unlock()

	if err := c.write(frame); err != nil {
		c.mu.Lock()
		delete(c.calls, id)
		delete(c.pendingSends, id)
		roaming := c.roam != nil && !c.closing
		c.mu.Unlock()
		// A WRITE THAT FAILED IS NOT A CALL THAT DID NOT HAPPEN. The frame may
		// have gone onto the pipe in part or in whole before the error, so what
		// this reports is the honest unknown rather than a refusal.
		//
		// A write that failed on a roaming client is the link dying a moment
		// before the reader noticed it. The person is about to see
		// `reconnecting`, so this call says the same thing rather than the
		// sentence that means it is over.
		if roaming {
			return nil, false, errors.New(c.roamingRefusal())
		}
		return nil, false, c.gone(err)
	}
	c.made.Add(1)

	if ctx == nil {
		ctx = context.Background()
	}
	timer := time.NewTimer(deadline)
	defer timer.Stop()
	for {
		select {
		case answer := <-waiting:
			return answer.payload, answer.answered, answer.err
		case <-ctx.Done():
			// The caller walked away from a call that is still out there.
			c.forget(id)
			return nil, false, ctx.Err()
		case <-timer.C:
			if c.isHeldForResend(id) {
				timer.Reset(deadline)
				continue
			}
			// AND THE DEADLINE IS THE UNKNOWN ITSELF. The engine may be working on
			// this call right now; what ran out is this end's patience. A live
			// connection is not declared gone for that — [Client.late] is the
			// honest sentence, and the rest of the room stays up.
			c.forget(id)
			return nil, false, c.late()
		}
	}
}

// late is what a deadline says on a connection that is still here.
//
// THE CONNECTION IS NOT GONE, AND SAYING SO WAS THE MEASURED DEFECT. The engine
// had applied the keystroke and the model's next sentence was already on screen
// when this window told the person their link had died. A pipe that actually
// broke still takes [Client.gone]; a redial in flight still says it is
// reconnecting; and a client the reader has already buried keeps the reader's
// own reason, because that one IS the connection being gone.
func (c *Client) late() error {
	c.mu.Lock()
	dead := c.dead
	roaming := c.reconnecting
	c.mu.Unlock()
	if dead != nil {
		return dead
	}
	if roaming {
		return errors.New(c.roamingRefusal())
	}
	return lateError{where: c.where()}
}

// ErrLate is what a call that outlived this end's patience matches with
// [errors.Is]. The engine may still be doing the work, so a surface that can
// say "still running" rather than "failed" reads it through this.
var ErrLate = errors.New("the engine did not answer in time")

// lateError is [Client.late]'s sentence, and it is [ErrLate].
type lateError struct{ where string }

func (e lateError) Error() string        { return e.where + lateCallTail }
func (e lateError) Is(target error) bool { return target == ErrLate }

// forget drops a call nobody is waiting for any more.
func (c *Client) forget(id uint64) {
	c.mu.Lock()
	delete(c.calls, id)
	delete(c.pendingSends, id)
	c.mu.Unlock()
}

func (c *Client) isHeldForResend(id uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.pendingSends[id]
	return c.reconnecting && ok
}

func (c *Client) resendUnanswered() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.roam != nil && c.roam.ResendUnanswered
}

func newSendClientID() string {
	return "rc-" + newClientID()
}

func hasRepeatClientID(method string, payload json.RawMessage) bool {
	switch method {
	case MethodSubmit, MethodFollowUp, MethodSteer:
	default:
		return false
	}
	if len(payload) == 0 {
		return false
	}
	var args struct {
		ClientID string `json:"clientId"`
	}
	return json.Unmarshal(payload, &args) == nil && args.ClientID != ""
}

func (c *Client) gapFrame(frame Frame) {
	var gap Gap
	if err := json.Unmarshal(frame.Payload, &gap); err != nil {
		return
	}
	if gap.Stream == 0 {
		gap.Stream = frame.ID
	}
	c.mu.Lock()
	s := c.streams[gap.Stream]
	var onGap func(Gap)
	if c.roam != nil {
		onGap = c.roam.OnGap
	}
	c.mu.Unlock()
	if s != nil && gap.First > 1 {
		s.mu.Lock()
		if s.seen < gap.First-1 {
			s.seen = gap.First - 1
		}
		s.mu.Unlock()
	}
	if onGap != nil {
		onGap(gap)
	}
}

// ── the typed doors ─────────────────────────────────────────────────────────

// Recent is this workspace's past conversations, as the engine's disk holds
// them. It is the remote answer to the welcome box's right column and the
// /resume picker's rows.
//
// AN ERROR IS AN EMPTY LIST, which is what the local door does with an
// unreadable session directory (cmd/codeaf's v3RecentSessions says why): this
// answers a list a person may never look at, and the one thing it must not do
// is take a keystroke away.
func (c *Client) Recent() []session.Summary {
	payload, err := c.call(nil, MethodSessionsRecent, nil)
	if err != nil {
		return nil
	}
	var rows []session.Summary
	if err := json.Unmarshal(payload, &rows); err != nil {
		return nil
	}
	return rows
}

// NewSession asks the engine to swap to a fresh session, and answers with the
// facts about it. It is /new, and the Welcome it returns replaces the one Dial
// got — the session file changed, and everything on screen that names it has to
// name the new one.
func (c *Client) NewSession() (Welcome, error) {
	return c.swap(MethodSessionNew, nil)
}

// OpenSession asks the engine to swap to a session it already has, by transcript
// path. It is /resume, and the path came off [Client.Recent], so it is a path on
// the ENGINE's disk and is never resolved here.
func (c *Client) OpenSession(path string) (Welcome, error) {
	return c.swap(MethodSessionOpen, path)
}

// World is the engine machine's places root, walked: what home lists, what the
// tasks place reads its rows out of, and what the spend and search places each
// take one fact from ([MethodPlacesWorld]).
//
// THE ERROR IS ANSWERED AND NOT SWALLOWED, unlike [Client.Recent] next door,
// and the difference matters: a recent-sessions list that came back empty is a
// picker with no rows, which is a small wrong. A WORLD that came back empty is
// every place on the surface saying this machine has nothing on it — so the
// caller has to be able to tell "the engine has no world door" and "the call
// failed" from "there is genuinely nothing there", and only an error can carry
// the first two (cmd/codeaf's [hostWorld] is what does the telling).
func (c *Client) World() (session.World, error) {
	payload, err := c.call(nil, MethodPlacesWorld, nil)
	if err != nil {
		return session.World{}, err
	}
	var world session.World
	if err := json.Unmarshal(payload, &world); err != nil {
		return session.World{}, err
	}
	return world, nil
}

// TaskRecord is ONE ROW of the engine machine's record, read deeper than
// [Client.World] reads it: the last thing that piece of work said, and whether
// its journal is still on that machine's disk ([MethodPlacesTask]).
//
// THE ERROR IS ANSWERED AND NOT SWALLOWED, for [Client.World]'s reason narrowed
// to one card: a record that came back empty is a piece of work that said
// nothing at the end, and a call that failed is a card that has not been told
// yet. The surface draws a different line for each, and only an error can carry
// the second.
func (c *Client) TaskRecord(uri string, tail int) (session.TaskRecord, error) {
	payload, err := c.call(nil, MethodPlacesTask, PlacesTaskArgs{Transcript: uri, Tail: tail})
	if err != nil {
		return session.TaskRecord{}, err
	}
	var record session.TaskRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return session.TaskRecord{}, err
	}
	return record, nil
}

func (c *Client) Ledger(since time.Time) (LedgerReading, error) {
	payload, err := c.call(nil, MethodPlacesLedger, LedgerArgs{Since: since})
	if err != nil {
		return LedgerReading{}, err
	}
	var out LedgerReading
	err = json.Unmarshal(payload, &out)
	return out, err
}

func (c *Client) SearchConversations(terms string, limit int) ([]store.ConversationHit, error) {
	payload, err := c.call(nil, MethodPlacesSearch, SearchArgs{Terms: terms, Limit: limit})
	if err != nil {
		return nil, err
	}
	var out []store.ConversationHit
	err = json.Unmarshal(payload, &out)
	return out, err
}

func (c *Client) Archive(dir string, archived bool) error {
	_, err := c.call(nil, MethodPlacesArchive, ArchiveArgs{Dir: dir, Archived: archived})
	return err
}

func (c *Client) Snapshot(limit int) (store.MemoryShelves, error) {
	var out store.MemoryShelves
	payload, err := c.call(nil, MethodMemorySnapshot, limit)
	if err == nil {
		err = json.Unmarshal(payload, &out)
	}
	return out, err
}

func (c *Client) ChangedSince(at time.Time) (int, int, error) {
	payload, err := c.call(nil, MethodMemoryChanged, at)
	if err != nil {
		return 0, 0, err
	}
	var out MemoryChange
	if err := json.Unmarshal(payload, &out); err != nil {
		return 0, 0, err
	}
	return out.Learned, out.LetGo, nil
}

func (c *Client) UpdateMemory(id, text string) error {
	_, err := c.call(nil, MethodMemoryUpdate, MemoryUpdateArgs{ID: id, Text: text})
	return err
}
func (c *Client) ForgetMemory(id string) error {
	_, err := c.call(nil, MethodMemoryForget, id)
	return err
}
func (c *Client) RestoreMemory(id string) error {
	_, err := c.call(nil, MethodMemoryRestore, id)
	return err
}
func (c *Client) MemoryProvenance(id string) (string, string, time.Time, error) {
	payload, err := c.call(nil, MethodMemoryProvenance, id)
	if err != nil {
		return "", "", time.Time{}, err
	}
	var out MemoryOrigin
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", "", time.Time{}, err
	}
	return out.Session, out.Title, out.At, nil
}

// RememberAlways is /always through the conversation's own engine, answering
// the receipt that engine wrote — it is the one that knows where the rule holds.
func (c *Client) RememberAlways(text string, everywhere bool) (string, error) {
	payload, err := c.call(nil, MethodMemoryRememberAlways, MemoryAlwaysArgs{Text: text, Everywhere: everywhere})
	if err != nil {
		return "", err
	}
	var receipt string
	err = json.Unmarshal(payload, &receipt)
	return receipt, err
}

// AlwaysMemories is the bare /always: the rules in force for the conversation
// on the engine machine.
func (c *Client) AlwaysMemories(everywhere bool) ([]session.MemoryLine, error) {
	payload, err := c.call(nil, MethodMemoryAlways, MemoryAlwaysArgs{Everywhere: everywhere})
	if err != nil {
		return nil, err
	}
	var lines []session.MemoryLine
	err = json.Unmarshal(payload, &lines)
	return lines, err
}

// Remember and MoveMemory each answer the receipt the engine's
// conversation wrote: it is the one that knows where a line holds.
func (c *Client) Remember(text string) (string, error) {
	return c.receipt(MethodMemoryRemember, text)
}

func (c *Client) MoveMemory(id, scope string) (string, error) {
	return c.receipt(MethodMemoryMove, MemoryMoveArgs{ID: id, Scope: scope})
}

// MemoryProject is the owner the engine's conversation keeps project lines
// under, or "" when it has none or the engine could not say.
// MemoryProject asks the engine's conversation which owner its project lines
// land in. A wire that did not answer is an error and NOT "no project": a tab
// that read it as no project would draw this project's lines as another's and
// offer moves that land somewhere the person did not mean.
func (c *Client) MemoryProject() (string, error) {
	return c.receipt(MethodMemoryProject, nil)
}

func (c *Client) receipt(method string, args any) (string, error) {
	payload, err := c.call(nil, method, args)
	if err != nil {
		return "", err
	}
	var receipt string
	err = json.Unmarshal(payload, &receipt)
	return receipt, err
}

func (c *Client) Memories(query string) ([]session.MemoryLine, error) {
	payload, err := c.call(nil, MethodMemoryMemories, query)
	if err != nil {
		return nil, err
	}
	var lines []session.MemoryLine
	err = json.Unmarshal(payload, &lines)
	return lines, err
}

// HeldQuestions is what this session asked while nobody was attached, asked for
// over the wire rather than read off the welcome.
//
// THERE ARE TWO DOORS ONTO THE SAME LIST BECAUSE THERE ARE TWO MOMENTS. The
// welcome carries them so the first frame a returning surface draws already has
// them ([Client.Held]); this asks again, which is what a surface wants after it
// has answered one, after a session swap, or when it has been sitting attached
// for a while and something was raised on another surface's watch.
//
// AN ERROR IS AN ERROR HERE and not an empty list: "nothing is waiting" and
// "the far end did not answer" are different facts, and a surface that drew the second as the first would be quietly
// telling a person there is nothing to answer.
func (c *Client) HeldQuestions() ([]HeldQuestion, error) {
	payload, err := c.call(nil, MethodHeldQuestions, nil)
	if err != nil {
		return nil, err
	}
	var held []HeldQuestion
	if err := json.Unmarshal(payload, &held); err != nil {
		return nil, err
	}
	return held, nil
}

func (c *Client) swap(method string, args any) (Welcome, error) {
	payload, err := c.call(nil, method, args)
	if err != nil {
		return Welcome{}, err
	}
	var welcome Welcome
	if err := json.Unmarshal(payload, &welcome); err != nil {
		return Welcome{}, err
	}
	c.mu.Lock()
	c.welcome = welcome
	c.mu.Unlock()
	// A SWAP DOES NOT MOVE THE KEYBOARD, and the fresh welcome says who has it
	// so that a surface reading this one does not forget what the last one told
	// it. It goes through the same door a live hand-over does.
	c.drives(welcome.Driver)
	// A SWAP IS A NEW CONVERSATION, so the replica is refilled rather than
	// updated: everything in it — the name, the spending, the weight — belonged
	// to the session that just closed.
	c.facts.fill(welcome.Facts)
	return welcome, nil
}

// ── the agent ───────────────────────────────────────────────────────────────

// Agent is the engine's session as internal/tui3 sees it: every method of
// tui3.Agent, plus the rewind pair that surface type-asserts for
// (internal/tui3's rewind.go). It holds no state of its own — it is a handle on
// whichever session the engine currently has open, which is why /new and
// /resume keep using the same one.
type Agent struct{ c *Client }

// CheckWork reads the session's own gate. An older engine has no new call.
func (a *Agent) CheckWork() error {
	return a.CheckWorkContext(context.Background())
}

// CheckWorkContext bounds an ownership check made before a surface sends.
func (a *Agent) CheckWorkContext(ctx context.Context) error {
	if !a.c.Welcome().WorkAdmission {
		return nil
	}
	_, err := a.c.call(ctx, MethodCheckWork, nil)
	return err
}

// TaskRoom reads the bounded tail of a node whose record URI may not exist yet.
func (a *Agent) TaskRoom(id uint64, tail int) (session.TaskRecord, error) {
	payload, err := a.c.call(nil, MethodTaskRoom, TaskRoomArgs{ID: id, Tail: tail})
	if err != nil {
		return session.TaskRecord{}, err
	}
	var record session.TaskRecord
	if err := json.Unmarshal(payload, &record); err != nil {
		return session.TaskRecord{}, err
	}
	return record, nil
}

// SteerTask carries a correction to the engine's node and keeps its whole
// receipt: delivered, delivered-and-woke, or held on the task's record while its
// work is being checked (internal/session's [session.SteerReceipt]).
//
// It is the unnamed send — nothing about it can be recognised if it is sent
// twice — and it stays because callers that have no way to number their sends
// still have to be able to steer. [Agent.SteerTaskFrom] is the one a surface
// uses.
func (a *Agent) SteerTask(id uint64, line string) (session.SteerReceipt, error) {
	return a.steerWith(TaskSteerArgs{ID: id, Text: line})
}

// SteerTaskFrom carries the same correction WITH THE SURFACE'S OWN NAME FOR THE
// SEND on it, so that a crossing this end never heard the answer to can be
// asked again without the worker being corrected twice ([TaskSteerArgs] states
// the whole law).
//
// A SEND WITH NO IDENTITY TAKES THE UNNAMED DOOR, exactly as the local engine's
// does: an empty [session.SteerSource] is a caller saying it cannot name this
// send, and inventing one here would be this end promising a guarantee its
// caller cannot keep.
// THE CONVERSATION IT WAS WRITTEN FOR CROSSES WITH IT and is checked there
// ([TaskSteerArgs.Session]), because this handle keeps pointing at the engine
// after /resume or /new have changed which conversation is open behind it.
func (a *Agent) SteerTaskFrom(id uint64, line string, from session.SteerSource) (session.SteerReceipt, error) {
	if from.Scope == "" || from.Seq == 0 {
		return a.SteerTask(id, line)
	}
	// A BOUND SEND IS NOT PUT ON THE WIRE UNLESS THE FAR END ENFORCES THE BINDING.
	// An engine built before [Welcome.SteerOwner] reads Session as an unknown
	// field and delivers anyway, so transmitting here would risk the correction
	// landing in whatever conversation that engine now has open. Nothing crosses;
	// the caller keeps the words ([session.ErrConversationUnchecked]).
	if from.Conversation != "" && !a.c.Welcome().SteerOwner {
		return session.SteerReceipt{}, session.ErrConversationUnchecked
	}
	return a.steerWith(TaskSteerArgs{
		ID: id, Text: line,
		Scope: from.Scope, Seq: from.Seq, Said: from.At,
		Session: from.Conversation,
	})
}

// SteerRepeatKnown answers for THE MACHINE AT THE OTHER END, off what it said
// at the door ([Welcome.SteerRepeat]) — a fact this end could not otherwise
// know until it had already asked twice.
//
// AND IT IS RE-READ RATHER THAN REMEMBERED. /new, /resume and a reconnect all
// replace the welcome, and the engine behind it can change with them.
func (a *Agent) SteerRepeatKnown() bool { return a.c.Welcome().SteerRepeat }

// steerWith is the one crossing both doors take.
//
// A CALL NOBODY ANSWERED IS MARKED AS ONE. It is the only error on this door
// that a caller may respond to by sending the same words again, so it arrives
// wearing [session.ErrSendUnanswered] rather than as bare text, and every other
// failure stays the engine's own sentence exactly as it always was.
func (a *Agent) steerWith(args TaskSteerArgs) (session.SteerReceipt, error) {
	payload, answered, err := a.c.callAnswered(nil, MethodTaskSteer, args, callDeadline)
	if err != nil {
		if !answered {
			return session.SteerReceipt{}, unanswered{said: err}
		}
		return session.SteerReceipt{}, err
	}
	var steered TaskSteered
	if err := json.Unmarshal(payload, &steered); err != nil {
		return session.SteerReceipt{}, err
	}
	// A REFUSAL, AND A DELIVERY DID NOT HAPPEN. The words are still the caller's
	// to keep; what they may not do is aim them at this id again here.
	if steered.Elsewhere {
		return session.SteerReceipt{}, session.ErrNotThatConversation
	}
	// AND AN OUTCOME NOBODY CAN NAME KEEPS THE SEND. It reads exactly as a call
	// nobody answered, because that is what the caller must do with it.
	if steered.Uncertain {
		return session.SteerReceipt{}, unanswered{said: errors.New(steerUncertainWord)}
	}
	receipt := session.SteerReceipt{
		Waiting:   steered.Waiting,
		Held:      steered.Held,
		Direction: steered.Direction,
		Landing:   steered.Landing,
		Again:     steered.Again,
	}
	// An engine too old to send its own sentence still gets one, in the words the
	// local door would have used for the same fact.
	if strings.TrimSpace(receipt.Landing) == "" && !receipt.Held {
		receipt.Landing = session.SteerDelivered(receipt.Waiting)
	}
	return receipt, nil
}

// unanswered carries a call nobody answered while answering
// errors.Is([session.ErrSendUnanswered]). It keeps its OWN sentence rather than
// wrapping with %w, for [session.ErrNobodyToRead]'s reason: the sentence is
// shown to a person, and a wrap would append the sentinel's words to a line
// that already says them.
type unanswered struct{ said error }

func (e unanswered) Error() string { return e.said.Error() }
func (e unanswered) Unwrap() error { return session.ErrSendUnanswered }

// steerUncertainWord is what the engine's own unknown outcome reads as here. It
// is spelled on this side because the frame carries the FACT and not a sentence
// ([TaskSteered.Uncertain]).
const steerUncertainWord = "the engine could not say whether that correction was kept"

// Cancel asks the engine to stop the prefixed work id and keeps its sentence.
func (a *Agent) Cancel(id string) (string, error) {
	payload, err := a.c.call(nil, MethodTaskStop, TaskStopArgs{ID: id})
	if err != nil {
		return "", err
	}
	var stopped TaskStopped
	if err := json.Unmarshal(payload, &stopped); err != nil {
		return "", err
	}
	return stopped.Line, nil
}

// StartTask commissions the work on the engine machine and returns its receipt:
// id, title, and the engine's line about where the work stands (empty on every
// ordinary start).
//
// IT IS AN ORDINARY CALL WITH THE ORDINARY DEADLINE. It used to be given the
// engine's shaper window and five seconds more, because the engine held the
// command while a model wrote the brief; the engine admits at once now and the
// brief is written beside the work (internal/session's task_shape.go), so there
// is nothing on the far side worth a longer wait.
func (a *Agent) StartTask(ctx context.Context, brief string, solo bool) (uint64, string, string, error) {
	payload, err := a.callTaskStart(ctx, MethodTaskStart, TaskStartArgs{Brief: brief, Solo: solo})
	if err != nil {
		return 0, "", "", err
	}
	var started TaskStarted
	if err := json.Unmarshal(payload, &started); err != nil {
		return 0, "", "", err
	}
	return started.ID, started.Title, started.Note, nil
}

// Delegates is the programs the engine machine's build carries, as the surface
// draws its rows from them (internal/session's delegate_door.go). A failed read
// is the zero report — no rows — because a list is a reading and never worth a
// refusal at the door.
func (a *Agent) Delegates() session.DelegateReport {
	payload, err := a.c.call(context.Background(), MethodDelegateList, nil)
	if err != nil {
		return session.DelegateReport{}
	}
	var report session.DelegateReport
	if err := json.Unmarshal(payload, &report); err != nil {
		return session.DelegateReport{}
	}
	return report
}

// StartDelegate hands the brief to the named program on the engine machine
// and returns the same receipt StartTask does. It is an ordinary call with the
// ordinary deadline: the engine admits the run at once.
func (a *Agent) StartDelegate(ctx context.Context, name, brief string) (uint64, string, string, error) {
	payload, err := a.callTaskStart(ctx, MethodDelegateStart, DelegateStartArgs{Name: name, Brief: brief})
	if err != nil {
		return 0, "", "", err
	}
	var started TaskStarted
	if err := json.Unmarshal(payload, &started); err != nil {
		return 0, "", "", err
	}
	return started.ID, started.Title, started.Note, nil
}

// StartTaskEffort is [Agent.StartTask] with the one-task effort word said
// (`/task --best`, `/task --cheap`); the engine's router reads it for this task
// and nothing after it.
func (a *Agent) StartTaskEffort(ctx context.Context, brief string, solo bool, effort string) (uint64, string, string, error) {
	payload, err := a.callTaskStart(ctx, MethodTaskStart, TaskStartArgs{Brief: brief, Solo: solo, Effort: effort})
	if err != nil {
		return 0, "", "", err
	}
	var started TaskStarted
	if err := json.Unmarshal(payload, &started); err != nil {
		return 0, "", "", err
	}
	return started.ID, started.Title, started.Note, nil
}

// A start whose answer never arrived may already have created work on the engine.
func (a *Agent) callTaskStart(ctx context.Context, method string, args any) (json.RawMessage, error) {
	payload, answered, err := a.c.callAnswered(ctx, method, args, callDeadline)
	if err != nil && !answered {
		return nil, unanswered{said: err}
	}
	return payload, err
}

// RedoStronger runs a task again on the engine machine with a stronger crew
// (`/redo stronger`); row 0 is the newest task the conversation started.
func (a *Agent) RedoStronger(ctx context.Context, row uint64) (uint64, string, error) {
	payload, err := a.c.call(ctx, MethodTaskRedoStronger, TaskRedoArgs{ID: row})
	if err != nil {
		return 0, "", err
	}
	var started TaskStarted
	if err := json.Unmarshal(payload, &started); err != nil {
		return 0, "", err
	}
	return started.ID, started.Title, nil
}

// StartPlannerRun opens the adaptive form on the engine machine.
func (a *Agent) StartPlannerRun(ctx context.Context, brief, hint string) (string, string, error) {
	payload, err := a.c.call(ctx, MethodPlannerStart, PlannerStartArgs{Brief: brief, Hint: hint})
	if err != nil {
		return "", "", err
	}
	var started PlannerStarted
	if err := json.Unmarshal(payload, &started); err != nil {
		return "", "", err
	}
	return started.ID, started.Title, nil
}

// Agent is the handle onto the engine's current session.
func (c *Client) Agent() *Agent { return &Agent{c: c} }

// Client is the connection under this agent, for a door that needs the session
// seams as well as the conversation ones.
func (a *Agent) Client() *Client { return a.c }

// Submit runs one turn and streams its events.
//
// THE CONTEXT BOUNDS THE CALL AND NOT THE TURN. Locally, cancelling the context
// handed to Submit cancels the work; here it can only cancel the round trip that
// STARTS the work, because the work is on another machine. The surface's own
// cancel is [Agent.Interrupt], which is a frame of its own and travels, so
// nothing a person can press is lost — but a caller reading this method's
// signature should know which of the two it is holding.
func (a *Agent) Submit(ctx context.Context, text string) (<-chan session.Event, error) {
	args := SubmitArgs{Text: text}
	if a.c.resendUnanswered() {
		args.ClientID = newSendClientID()
	}
	return a.open(ctx, MethodSubmit, args)
}

// SubmitMessage is Submit with what the door knows about the message beyond its
// words ([session.Agent.SubmitMessage]): it travels on the same call, so the
// engine records the words and the mark on one line or neither.
//
// A queued mark goes only to an engine that said it keeps one
// ([Welcome.QueuedMarks]); to any other the words go without it, so the record
// reads "not known to be queued" rather than carrying a fact it dropped.
func (a *Agent) SubmitMessage(ctx context.Context, message session.Submission) (<-chan session.Event, error) {
	if err := a.refuseUnkeptMarks(message); err != nil {
		return nil, err
	}
	message.Queued = message.Queued && a.QueuedMarksKnown()
	if argsOf(message).composed() {
		_, events, err := a.SubmitComposed(ctx, message)
		return events, err
	}
	mark := argsOf(message)
	mark.Queued = false
	if a.MessageRepeatKnown() {
		mark.ClientID = ""
	}
	if mark.marked() && !a.MessageMarksKnown() {
		return nil, errors.New("engine: this engine cannot keep a message's description; update it before sending")
	}
	args := argsOf(message)
	if args.ClientID == "" && a.c.resendUnanswered() {
		args.ClientID = newSendClientID()
	}
	return a.open(ctx, MethodSubmit, args)
}

// SubmitComposed is Submit for a message that carries pictures and what the
// person marked on them ([session.Agent.SubmitComposed]). The engine reads the
// files, on ITS machine, so the paths must mean something there; an engine that
// has not said it takes them is refused BEFORE ANYTHING IS SENT, because run as
// its words alone the pictures would be silently dropped.
func (a *Agent) SubmitComposed(ctx context.Context, message session.Submission) (session.SubmissionReceipt, <-chan session.Event, error) {
	if !a.ComposedKnown() {
		return session.SubmissionReceipt{}, nil, errors.New("engine: this engine cannot take pictures with a message; update it before sending")
	}
	if err := a.refuseUnkeptMarks(message); err != nil {
		return session.SubmissionReceipt{}, nil, err
	}
	args := argsOf(message)
	if !args.composed() && !a.MessageReceiptsKnown() {
		return session.SubmissionReceipt{}, nil, errors.New("engine: this host cannot acknowledge an ordinary message identity; update it before requesting a receipt")
	}
	args.WantReceipt = true
	payload, err := a.c.call(ctx, MethodSubmit, args)
	if err != nil {
		return session.SubmissionReceipt{}, nil, err
	}
	var ref StreamRef
	if err := json.Unmarshal(payload, &ref); err != nil {
		return session.SubmissionReceipt{}, nil, err
	}
	if ref.Receipt == nil {
		return session.SubmissionReceipt{}, nil, errors.New("engine: the engine took the message without saying how")
	}
	return *ref.Receipt, a.c.stream(ref.Stream).events(), nil
}

// ComposedKnown is what the engine said in its welcome about taking a message
// that carries pictures.
func (a *Agent) ComposedKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.ComposedMessages })
}

// SteerMessage is Steer with what the door knows about the correction beyond
// its words ([session.Agent.SteerMessage]). An engine that has not said it keeps
// a correction's mark is refused BEFORE ANYTHING IS SENT: run as its words
// alone it would lose what the person read, and the correction would already be
// in the turn. A submission with no mark is Steer.
func (a *Agent) SteerMessage(message session.Submission) (<-chan session.Event, error) {
	if err := a.refuseUnkeptMarks(message); err != nil {
		return nil, err
	}
	if argsOf(message).composed() {
		return nil, errors.New("engine: a correction carries no pictures; send them as a message")
	}
	mark := argsOf(message)
	if a.MessageRepeatKnown() {
		mark.ClientID = ""
	}
	if !mark.marked() {
		if message.ClientID != "" {
			return a.open(nil, MethodSteer, argsOf(message))
		}
		return a.Steer(message.Text)
	}
	if !a.SteerMarksKnown() {
		return nil, errors.New("engine: this engine cannot keep a correction's description; update it before sending")
	}
	args := argsOf(message)
	if args.ClientID == "" && a.c.resendUnanswered() {
		args.ClientID = newSendClientID()
	}
	return a.open(nil, MethodSteer, args)
}

// FollowUpMessage is FollowUp with what the door knows about the message beyond
// its words ([session.Agent.FollowUpMessage]), refused before anything is sent
// to an engine that has not said it keeps a follow-up's mark. Its stream is
// remembered for the take-back exactly as a plain follow-up's is.
func (a *Agent) FollowUpMessage(message session.Submission) (<-chan session.Event, error) {
	if err := a.refuseUnkeptMarks(message); err != nil {
		return nil, err
	}
	if argsOf(message).composed() {
		return nil, errors.New("engine: a queued message carries no pictures; send them as a message")
	}
	mark := argsOf(message)
	if a.MessageRepeatKnown() {
		mark.ClientID = ""
	}
	if !mark.marked() {
		// A creation context alone goes to an engine that keeps marks, and is
		// left behind by one that does not: the team is then unknown there.
		if (message.Creation != nil && a.FollowUpMarksKnown()) || message.ClientID != "" {
			return a.followUp(argsOf(message))
		}
		return a.FollowUp(message.Text)
	}
	if !a.FollowUpMarksKnown() {
		return nil, errors.New("engine: this engine cannot keep a follow-up's description; update it before sending")
	}
	return a.followUp(argsOf(message))
}

// MessageMarksKnown, SteerMarksKnown and FollowUpMarksKnown are what the
// engine said in its welcome about keeping a mark on Submit, Steer and
// FollowUp, so a surface can refuse a marked message before it queues it.
func (a *Agent) MessageMarksKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.MessageMarks })
}

func (a *Agent) SteerMarksKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.SteerMarks })
}

func (a *Agent) FollowUpMarksKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.FollowUpMarks })
}

func (a *Agent) welcomeSays(fact func(Welcome) bool) bool {
	a.c.mu.Lock()
	defer a.c.mu.Unlock()
	return fact(a.c.welcome)
}

// QueuedMarksKnown is whether the engine keeps a queued mark ([Welcome.QueuedMarks]).
func (a *Agent) QueuedMarksKnown() bool { return a.c.Welcome().QueuedMarks }

// SubmitBash explicitly runs the person's command; ordinary Submit never
// interprets message content as executable shell syntax.
func (a *Agent) SubmitBash(ctx context.Context, text string) (<-chan session.Event, error) {
	return a.open(ctx, MethodSubmitBash, SubmitArgs{Text: text})
}

// SubmitImage is Submit with pictures. THE BYTES ARE READ HERE, on the machine
// the person is sitting at, because that is the only machine the path means
// anything on: /image points at a file on their laptop and the engine has no way
// to open it. The same two ceilings the local lane applies are applied here
// (internal/session's image.go), for the same reason and one more — an
// unchecked path would put a multi-gigabyte file through an ssh pipe before
// anybody discovered it was too big.
func (a *Agent) SubmitImage(ctx context.Context, text string, images []session.Image) (<-chan session.Event, error) {
	loaded, err := loadImages(images)
	if err != nil {
		return nil, err
	}
	return a.open(ctx, MethodSubmitImage, SubmitImageArgs{Text: text, Images: loaded})
}

// FollowUp queues a message for after this turn and returns the stream that turn
// will run on. The stream id is remembered against the channel handed back,
// because the take-back ([Agent.UnqueueFollowUp]) names the stream and the wire
// needs the id that channel stands for.
// SendOrgMessage submits to the host's conversation queue. Accepted turns are
// announced through Follow, including to the sender.
func (a *Agent) OrgMessagesKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.OrgMessages })
}

func (a *Agent) OrgMessageFilesKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.OrgMessageFiles })
}

func (a *Agent) SendOrgMessage(message session.Submission, files ...WireFile) error {
	if len(files) > 0 && !a.OrgMessageFilesKnown() {
		return errors.New("update the session host before sending attachments")
	}
	args := argsOf(message)
	args.Files = files
	_, err := a.c.call(nil, MethodFollowUp, args)
	return err
}

func (a *Agent) FollowUp(text string) (<-chan session.Event, error) {
	return a.followUp(SubmitArgs{Text: text})
}

// followUp is the FollowUp call's one body, plain or marked.
func (a *Agent) followUp(args SubmitArgs) (<-chan session.Event, error) {
	if args.ClientID == "" && a.c.resendUnanswered() {
		args.ClientID = newSendClientID()
	}
	payload, err := a.c.call(nil, MethodFollowUp, args)
	if err != nil {
		return nil, err
	}
	var ref StreamRef
	if err := json.Unmarshal(payload, &ref); err != nil {
		return nil, err
	}
	if ref.Stream == 0 {
		done := make(chan session.Event)
		close(done)
		return done, nil
	}
	s := a.c.stream(ref.Stream)
	s.keepFollowRef(&a.c.followRefs, ref.Stream)
	return s.events(), nil
}

// UnqueueFollowUp takes ONE queued follow-up back out, named by the stream the
// surface has held since the moment it queued (internal/tui3's followup.go).
// The local channel is translated to the stream id the FollowUp call minted,
// and the far end — where the queue actually lives — takes the message off by
// it.
//
// FALSE IS A REAL ANSWER AND NOT A FAILURE: the turn drained the queue before
// the press (the message's turn already started, so the words are no longer
// the surface's to take back), the stream was never a queued follow-up here,
// or the connection failed. A call that could not be made at all also reads as
// false — which is what lets this door ride a wire that predates it: an older
// engine answers "no such method" and the take-back does what it did before
// the door existed, which is nothing.
func (a *Agent) UnqueueFollowUp(ch <-chan session.Event) bool {
	id, ok := a.c.followRefs.take(ch)
	if !ok {
		return false
	}
	out, err := a.c.call(nil, MethodUnqueueFollowUp, UnqueueArgs{Stream: id})
	if err != nil {
		// THE PRESS FAILED ON THE ROAD, NOT IN THE QUEUE: the receipt stays, so
		// a second press can try again on a link that came back.
		a.c.mu.Lock()
		s := a.c.streams[id]
		a.c.mu.Unlock()
		if s != nil {
			s.keepFollowRef(&a.c.followRefs, id)
		}
		return false
	}
	var answered bool
	if json.Unmarshal(out, &answered) != nil {
		return false
	}
	return answered
}

// followRefs is the stream receipts, as a map with its own lock so the Client
// needs no extra guarding on this field.
type followRefs struct {
	mu   sync.Mutex
	byCh map[<-chan session.Event]uint64
}

func (f *followRefs) add(ch <-chan session.Event, id uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.byCh == nil {
		f.byCh = map[<-chan session.Event]uint64{}
	}
	f.byCh[ch] = id
}

func (f *followRefs) take(ch <-chan session.Event) (uint64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.byCh[ch]
	if ok {
		delete(f.byCh, ch)
	}
	return id, ok
}

// forget empties the receipts, for [Client.bury]: the connection that minted
// those stream ids is gone, and the next one numbers streams from its own zero.
func (f *followRefs) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byCh = map[<-chan session.Event]uint64{}
}

// Steer puts words into the running turn on the engine machine and returns the
// same live tail the local agent returns. It is its own method because FollowUp
// promises a later turn while Steer promises the next step boundary of this
// one; making the far end infer which was meant would erase the person's
// intent at the wire.
func (a *Agent) Steer(text string) (<-chan session.Event, error) {
	args := SubmitArgs{Text: text}
	if a.c.resendUnanswered() {
		args.ClientID = newSendClientID()
	}
	return a.open(nil, MethodSteer, args)
}

// open is the stream-opening calls' one body: the call, the [StreamRef] it
// answers with, and the channel that turn's events arrive on.
func (a *Agent) open(ctx context.Context, method string, args any) (<-chan session.Event, error) {
	payload, err := a.c.call(ctx, method, args)
	if err != nil {
		return nil, err
	}
	var ref StreamRef
	if err := json.Unmarshal(payload, &ref); err != nil {
		return nil, err
	}
	if ref.Stream == 0 {
		done := make(chan session.Event)
		close(done)
		return done, nil
	}
	return a.c.stream(ref.Stream).events(), nil
}

// Interrupt cancels the in-flight turn. IT DOES NOT WAIT and it reports nothing:
// the interface says so, and a key that is pressed to stop something must not
// itself become a thing that blocks. A dead connection swallows it, which is
// exactly what a dead connection does to the turn as well.
func (a *Agent) Interrupt() { a.InterruptFor(session.StopByPerson) }

// InterruptFor is the same stop with the door on it, for the machinery stops
// that are not a person. An engine too old to read the argument sees the stop it
// always saw.
func (a *Agent) InterruptFor(door session.StopDoor) {
	_, _ = a.c.call(nil, MethodInterrupt, InterruptArgs{Door: string(door)})
}

// InterruptWithin is a person's stop with its bound on it: the engine abandons
// a turn that has not let go by then ([InterruptArgs]). Like every stop it
// does not wait and reports nothing.
func (a *Agent) InterruptWithin(grace time.Duration) { _ = a.InterruptWithinErr(grace) }

// InterruptWithinErr carries back the engine's refusal when the caller needs to show it.
func (a *Agent) InterruptWithinErr(grace time.Duration) error {
	_, err := a.c.call(nil, MethodInterrupt, InterruptArgs{Door: string(session.StopByPerson), Within: grace.Milliseconds()})
	return err
}

// InterruptWithinFor is [Agent.InterruptWithin] through a named door. The
// engine bounds the person's Pause as it bounds their Stop; an engine built
// before that reads the door and stops the turn unbounded.
func (a *Agent) InterruptWithinFor(door session.StopDoor, grace time.Duration) {
	_, _ = a.c.call(nil, MethodInterrupt, InterruptArgs{Door: string(door), Within: grace.Milliseconds()})
}

// AnswerLaneOffer answers the question a stalled PINNED lane raises: the
// machine this person named has gone quiet, there is somewhere else to go, and
// a pin is asked rather than overridden. The `y` they pressed takes this road
// home (wire.go's [MethodAnswerLaneOffer]).
//
// FALSE IS A REAL ANSWER AND NOT A FAILURE — the lane came good while the
// person was reaching for the key, the request finished, or the question aged
// out ([provider.AnswerOffer] states it) — so a call that could not be made at
// all reads as false too, and the surface draws nothing either way. That is
// what lets this door ride a wire version that predates it: an older engine
// answers "no such method" and the key does what it did before the door
// existed, which is nothing.
func (a *Agent) AnswerLaneOffer(yes bool) bool {
	out, err := a.c.call(nil, MethodAnswerLaneOffer, yes)
	if err != nil {
		return false
	}
	var answered bool
	if json.Unmarshal(out, &answered) != nil {
		return false
	}
	return answered
}

// StopWork asks the engine to end all work in this conversation and suppress wakes.
func (a *Agent) StopWork() error {
	_, err := a.c.call(nil, MethodStopWork, nil)
	return err
}

// Compact runs a compaction pass on the far side.
//
// IT WAITS AS LONG AS A PASS CAN TAKE, not [callDeadline]. A pass may ask the
// model for a summary, which on a slow model is longer than ten seconds, and a
// surface that gave up sooner said "did not answer in time" about a pass that
// landed a moment later. The surface asks from a command rather than from its
// update loop, so the longer wait is a line saying "compacting…", never a
// terminal that stops drawing. It runs beside the ordered lane (callclass.go's
// [classWork]), so nothing the person sends meanwhile queues behind it.
func (a *Agent) Compact(ctx context.Context) error {
	result, err := a.c.callWithin(ctx, MethodCompact, nil, session.CompactPatience)
	if err == nil && len(result) > 0 && string(result) != "null" {
		var why string
		if json.Unmarshal(result, &why) == nil && why != "" {
			return &session.SummarySkipped{Why: why}
		}
	}
	return err
}

// Close flushes the REMOTE session file and leaves this connection standing.
//
// That is the whole difference between it and [Client.Close], and it is a
// difference the surface depends on: /new and /resume both close the agent they
// are holding before asking for the next one (internal/tui3's app.go and
// welcome.go), and a Close that hung up the ssh process would make the second
// conversation impossible. The connection is the DOOR; the session is what is
// behind it, and only cmd/codeaf shuts the door.
func (a *Agent) Close() error {
	return a.finishSaving(MethodClose, nil)
}

// finishSaving gives departures their saving budget and distinguishes a missing reply from a refusal.
func (a *Agent) finishSaving(method string, args any) error {
	a.c.mu.Lock()
	a.c.localSaved = false
	a.c.mu.Unlock()
	_, answered, err := a.c.callAnswered(nil, method, args, executor.DrainWithin)
	if err != nil && !answered {
		err = errors.Join(session.ErrSavingUnanswered, err)
		if a.LocalDurable() {
			err = syncwords.UploadFailure(err)
		}
	}
	return session.SavingError(a.c.Welcome().SessionFile, err)
}

// WorkOutlivesExit says whether this conversation keeps working once the view
// goes. It is [Welcome.Persistent] — the engine's own statement of its lifetime,
// which is the only honest source: a conversation hosted by the daemon on this
// laptop names no machine at all, so nothing about the transport or the host
// name can be read for it.
func (a *Agent) WorkOutlivesExit() bool { return a.c.Welcome().Persistent }

// Detach lets go of this VIEW of the conversation, which is what a terminal
// closing means: the window is gone and the work need not be.
//
// Running work stays on its host. A paired writer with no remaining work
// finishes saving before acknowledging departure, so its final failure still
// reaches the terminal. A one-shot engine ends with its connection and always
// interrupts and flushes before leaving.
//
// Every request is bounded, and the surface restores while slow saving finishes.
func (a *Agent) Detach() error {
	if a.WorkOutlivesExit() {
		return a.finishSaving(MethodDetach, nil)
	}
	a.Interrupt()
	return a.Close()
}

// DetachAndWait joins an idle chat's closing release before acknowledging
// departure, so its terminal can safely stop coordinating afterwards.
func (a *Agent) DetachAndWait() error {
	if !a.WorkOutlivesExit() {
		return a.Detach()
	}
	return a.finishSaving(MethodDetach, DetachArgs{WaitRelease: true})
}

// Model is the model the next request will use.
//
// IT IS A MEMORY READ. The engine states this at the door and again whenever it
// moves, so the status line asks nothing (replica.go states the whole law, and
// PERF.md pins it: a View over --host issues zero far calls).
func (a *Agent) Model() string { return a.c.facts.read().Model }

// SetConversationModels is an acknowledged, non-interrupting conversation pick.
func (a *Agent) SetConversationModels(pair session.ConversationModels) ([]session.ModelSwitch, error) {
	raw, err := a.c.call(nil, MethodSetConversationModels, pair)
	if err != nil {
		return nil, err
	}
	var notes []session.ModelSwitch
	if err := json.Unmarshal(raw, &notes); err != nil {
		return nil, err
	}
	return notes, nil
}

func (a *Agent) SetAutomaticModels(enabled bool) error {
	_, err := a.c.call(nil, MethodSetAutomaticModels, enabled)
	return err
}

func (a *Agent) LastModel() string { return a.ModelIdentity().Last }

func (a *Agent) ModelIdentity() session.ModelIdentity {
	if state := a.c.facts.read().ModelIdentity; state != nil {
		return *state
	}
	return session.ModelIdentity{Selected: a.Model()}
}

// SetModel swaps it, and the surface's own copy moves with it.
//
// THE LOCAL WRITE IS NOT A SECOND AUTHORITY. The engine announces the change to
// every surface on this conversation, with a revision that lands over the top of
// what is assumed here; the assumption only covers the round trip, which is the
// gap in which a person who pressed a key is looking at the row it changed.
func (a *Agent) SetModel(model string) {
	a.c.settingError.Store(&settingResult{err: a.SetModelChecked(model)})
}

// SetModelChecked reports this call's ownership refusal with the ordinary RPC policy.
func (a *Agent) SetModelChecked(model string) error {
	previous := a.Model()
	a.c.facts.setModel(model)
	_, err := a.c.call(nil, MethodSetModel, model)
	var refusal *executor.WorkRefusal
	if !errors.As(err, &refusal) {
		err = nil
	} else {
		a.c.facts.setModel(previous)
	}
	return err
}

// SetHostedModel waits for the hosted engine to accept the model before updating local facts.
func (a *Agent) SetHostedModel(model string) error {
	if _, err := a.c.call(nil, MethodSetModel, model); err != nil {
		return err
	}
	a.c.facts.setModel(model)
	return nil
}

type settingResult struct{ err error }

// SettingError reads the last ownership refusal without crossing the wire.
func (a *Agent) SettingError() error {
	if result := a.c.settingError.Load(); result != nil {
		return result.err
	}
	return nil
}

// SetSpendRail waits for the engine to bind the new conversation limit before
// a setting receipt can claim that the open chat has it.
func (a *Agent) SetSpendRail(usd float64) error {
	_, err := a.c.call(nil, MethodSetSpendRail, usd)
	return err
}

// ResetSpendRail restores what this conversation inherited when it opened.
func (a *Agent) ResetSpendRail() error {
	_, err := a.c.call(nil, MethodResetSpendRail, nil)
	return err
}

// SpendRail reads the conversation limit the engine checks its next turn
// against, zero for none. An engine too old to say answers an error, which a
// caller reports as not knowing rather than as no limit.
func (a *Agent) SpendRail() (float64, error) {
	raw, err := a.c.call(nil, MethodSpendRail, nil)
	if err != nil {
		return 0, err
	}
	var usd *float64
	if err := json.Unmarshal(raw, &usd); err != nil {
		return 0, err
	}
	if usd == nil || *usd < 0 {
		return 0, errors.New("conversation limit response is not a non-negative amount")
	}
	return *usd, nil
}

// SetContextWindow is deliberately a no-op here. The surface's catalog belongs
// to the laptop; SetModel makes the engine consult its own catalog and move its
// own compaction point. The method remains on the interface for local agents
// and on the version-5 wire for compatibility with builds already in flight.
func (a *Agent) SetContextWindow(int) {}

// ReasoningFor is how hard one model is asked to think.
//
// IT IS THE READ THAT MADE THIS WHOLE FILE NECESSARY. internal/tui3's view.go
// asks it on every frame it draws — the level rides the model segment of the
// status row — so as a round trip it set the repaint rate of the terminal to the
// round-trip time of the link. The engine pushes the whole level map, keyed the
// way internal/session keys it, and this is a lookup in it.
func (a *Agent) ReasoningFor(model string) string {
	return a.c.facts.read().LevelFor(model)
}

// ReasoningLevels is every level this conversation holds, in one answer.
//
// IT IS THE DOOR THAT MAKES THE SURFACE'S OWN TABLE COMPLETE AT BOOT
// (internal/tui3's reasoninglevel.go). Asked one model at a time, a picker
// drawing a three-hundred-row catalog had three hundred questions to get
// through; the engine states the whole map instead, so this is one memory read
// of the replica and the surface has nothing left to discover.
func (a *Agent) ReasoningLevels() map[string]string {
	held := a.c.facts.read().Reasoning
	if len(held) == 0 {
		return nil
	}
	// A COPY, for [session.Agent.ReasoningLevels]' reason: the map inside the
	// replica is replaced under a lock by every push, and a caller ranging over
	// the live one while a fact frame lands is a race.
	levels := make(map[string]string, len(held))
	for model, level := range held {
		levels[model] = level
	}
	return levels
}

// SetReasoningFor sets it, moving the surface's own copy on [Agent.SetModel]'s
// terms — the picker's ctrl+t reads the level back the moment it sets one.
func (a *Agent) SetReasoningFor(model, level string) {
	a.c.facts.setLevel(model, level)
	_, _ = a.c.call(nil, MethodSetReasoningFor, ReasoningArgs{Model: model, Level: level})
}

// ResolveConsent answers one approval question for this call only.
func (a *Agent) ResolveConsent(id uint64, allow bool) {
	_, _ = a.c.call(nil, MethodConsent, ConsentArgs{ID: id, Allow: allow})
}

// ResolveConsentRemember answers one and says how long the answer lasts.
func (a *Agent) ResolveConsentRemember(id uint64, allow bool, scope session.ConsentScope) {
	_, _ = a.c.call(nil, MethodConsentRemember, ConsentArgs{ID: id, Allow: allow, Scope: scope})
}

// ResolveQuestion answers ONE QUESTION OF ANY LANE, whole, over the wire.
//
// IT IS THE METHOD THAT MAKES A QUESTION ANSWERABLE FROM A SURFACE AT ALL:
// internal/tui3 asserts an OPTIONAL interface on whatever agent it is holding
// and draws a page that can be READ and not answered for one that does not
// implement it. Every
// local chat surface holds this type — the engine runs in its own process even
// on this machine — so without this the question page was a page nobody could
// answer anywhere.
//
// THE ERROR COMES BACK. Every other resolver here drops it, because their
// answers cannot be refused: an approval either applies or the question is
// already gone. A question CAN be refused with something a person needs to read
// — the work it was about finished, somebody else answered it first — and the
// page draws exactly that sentence where its foot was.
// ClaimChatStart keeps launch ownership on the engine shared by all windows.
func (a *Agent) ClaimChatStart(id string) (bool, error) {
	raw, err := a.c.call(nil, MethodClaimChatStart, id)
	if err != nil {
		return false, err
	}
	var claimed bool
	if err := json.Unmarshal(raw, &claimed); err != nil {
		return false, err
	}
	return claimed, nil
}

func (a *Agent) ResolveQuestion(answer session.Answer) error {
	_, err := a.c.call(nil, MethodQuestionResolve, QuestionArgs{Answer: answer})
	return err
}

// SetAutonomy is `D`: it says which shape of question may be answered without
// asking, from now on, in this project. It carries the refusal back for
// [Agent.ResolveQuestion]'s reason — "clarification always waits for an answer"
// and "this conversation has no project" are both sentences a person has to read.
func (a *Agent) SetAutonomy(kind session.AskKind, policy session.Policy) error {
	_, err := a.c.call(nil, MethodSetAutonomy, AutonomyArgs{Kind: kind, Policy: policy})
	return err
}

// Autonomy is this project's question rules, read back over the same wire
// [Agent.SetAutonomy] writes them down. It is the half of the pair that was
// missing, and its absence was not a remote-only fault: the ordinary launch
// talks to its own engine through this client, so `/autonomy` and the settings
// rows that read it answered "no project" on every machine.
//
// A CONNECTION THAT CANNOT ANSWER RETURNS NIL, which is the same answer every
// other read on this agent gives and the honest one: rules that cannot be
// fetched are not drawn as rules that are.
func (a *Agent) Autonomy() map[session.AskKind]session.Policy {
	payload, err := a.c.call(nil, MethodAutonomy, nil)
	if err != nil {
		return nil
	}
	var rules map[session.AskKind]session.Policy
	if err := json.Unmarshal(payload, &rules); err != nil {
		return nil
	}
	return rules
}

// ResolveHarness answers one sub-harness offer.
func (a *Agent) ResolveHarness(id uint64, run bool, model string) {
	_, _ = a.c.call(nil, MethodHarness, HarnessArgs{ID: id, Run: run, Model: model})
}

// ResolveConnect answers one connect ask.
func (a *Agent) ResolveConnect(id string, approve bool) {
	_, _ = a.c.call(nil, MethodConnect, ConnectArgs{ID: id, Approve: approve})
}

// ResolveConnectKey answers one connect ask that arrived with NeedsKey.
func (a *Agent) ResolveConnectKey(id string, key string) {
	_, _ = a.c.call(nil, MethodConnectKey, ConnectArgs{ID: id, Key: key})
}

// NoteConnected tells the session an account is connected.
func (a *Agent) NoteConnected(service, account string) {
	_, _ = a.c.call(nil, MethodNoteConnected, ConnectedArgs{Service: service, Account: account})
}

// Title is the name the session gave itself, read from memory. The engine
// states it when the naming errand settles, which is the only moment it ever
// changes — so a surface that has one has the one the session earned, and one
// that has none is looking at a conversation that has not earned one yet.
func (a *Agent) Title() string { return a.c.facts.read().Title }

// ShortTitle is a compatibility alias; old remote labels never override the full name.
func (a *Agent) ShortTitle() string { return a.Title() }

// Usage is the session's running total, read from memory. The engine states it
// at every turn end, ahead of the EventTurnDone that the surface settles on
// (server.go's emit), so the figures a settle reads are that turn's.
func (a *Agent) Usage() session.Usage { return a.c.facts.read().Spent }

// ContextTokens is what the conversation weighs right now, read from memory. It
// is stated at a turn end and after a compaction — the two moments the figure
// moves — which is exactly where internal/tui3 asks for it (app.go's
// measureContext, which is written never to ask on the frame clock).
func (a *Agent) ContextTokens() int { return a.c.facts.read().ContextTokens }

// Transcript is the conversation so far, shaped for display.
func (a *Agent) Transcript() []session.DisplayEntry {
	return a.entries(MethodTranscript, nil)
}

// TranscriptPage reads one bounded page of the conversation's transcript ending
// before the absolute entry index before (zero for the tail). An older engine
// without the door answers "no such method", which comes back unchanged so the
// caller can fall back to the whole-transcript read.
func (a *Agent) TranscriptPage(ctx context.Context, before, limit int) (Page, error) {
	payload, err := a.c.call(ctx, MethodTranscriptPage, TranscriptPageArgs{
		Before: before,
		Limit:  limit,
	})
	if err != nil {
		return Page{}, err
	}
	var page Page
	if err := json.Unmarshal(payload, &page); err != nil {
		return Page{}, err
	}
	return page, nil
}

// EarlierHistory is the conversation above the session's latest compaction and
// where the pass's rewritten copy of it ends, which is what the surface scrolls
// back into. Empty for a session that has never been compacted, and empty for a
// connection that has dropped — the same answer as every other read on this
// agent, and the honest one either way: what cannot be fetched cannot be drawn,
// and an empty region leaves the transcript drawn exactly as it always was.
func (a *Agent) EarlierHistory() session.EarlierHistory {
	payload, err := a.c.call(nil, MethodEarlier, nil)
	if err != nil {
		return session.EarlierHistory{}
	}
	var history session.EarlierHistory
	_ = json.Unmarshal(payload, &history)
	return history
}

// ReadHistory reads the display record and preserves any refusal from the server.
func (a *Agent) ReadHistory() (session.Record, error) {
	var earlier session.EarlierHistory
	if err := a.readHistoryPart(MethodEarlier, &earlier); err != nil {
		return session.Record{}, err
	}
	var entries []session.DisplayEntry
	if err := a.readHistoryPart(MethodTranscript, &entries); err != nil {
		return session.Record{}, err
	}
	return session.Record{Earlier: earlier.Entries, Floor: earlier.Floor, Entries: entries}, nil
}

func (a *Agent) readHistoryPart(method string, out any) error {
	payload, err := a.c.call(nil, method, nil)
	if err != nil || len(payload) == 0 {
		return err
	}
	return json.Unmarshal(payload, out)
}

// RewindPoints is every place the conversation can be cut. It is half of the
// OPTIONAL pair internal/tui3's rewind.go type-asserts for, and this agent
// implements it so a remote session rewinds exactly like a local one.
func (a *Agent) RewindPoints() []session.RewindPoint {
	payload, err := a.c.call(nil, MethodRewindPoints, nil)
	if err != nil {
		return nil
	}
	var points []session.RewindPoint
	_ = json.Unmarshal(payload, &points)
	return points
}

// PlanSpend is the run's spending rolled up by seat, over the wire. It is the
// engine door internal/tui3's spend page asserts ([session.Agent.PlanSpend]),
// carried here so the block draws on a remote conversation exactly as it does
// on a local one.
//
// THE EMPTINESS LAW DECIDES ITS ERROR, and it is the whole of why this returns
// a slice and no error. The seat block is DRAWN FROM the lines it is handed, so
// a conversation with no plan and a link that cannot answer must both read as
// the same thing: nothing drawn. An engine older than this door answers "no
// such method", which lands here as a nil slice — the block is simply absent,
// which is what a remote conversation drew before the door existed.
// PlanTasks reads this conversation’s complete plan rows from the engine.
func (a *Agent) PlanTasks() []session.PlanTaskRow {
	payload, err := a.c.call(nil, MethodPlanTasks, nil)
	if err != nil {
		return nil
	}
	var rows []session.PlanTaskRow
	if json.Unmarshal(payload, &rows) != nil {
		return nil
	}
	return rows
}

// PlanTaskPage reads one complete task page from the engine.
func (a *Agent) PlanTaskPage(id string) (session.PlanTaskPage, bool) {
	page, found, err := a.ReadPlanTaskPage(id)
	if err != nil {
		return session.PlanTaskPage{}, false
	}
	return page, found
}

// ReadPlanTaskPage is [Agent.PlanTaskPage] with the engine's refusal kept.
//
// A READING WINDOW NEEDS THE REFUSAL. A page opened onto another
// conversation's program task reads nothing but this, and the one way it
// learns the conversation under it was replaced is the engine's own sentence
// ([ErrJoinedGone]) — which the plan capability's (page, found) shape has
// nowhere to put (internal/tui3's [tui3.TaskOwnerView.TaskPage]).
func (a *Agent) ReadPlanTaskPage(id string) (session.PlanTaskPage, bool, error) {
	payload, err := a.c.call(nil, MethodPlanTaskPage, PlanTaskPageArgs{ID: id})
	if err != nil {
		return session.PlanTaskPage{}, false, err
	}
	var result PlanTaskPageResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return session.PlanTaskPage{}, false, err
	}
	return result.Page, result.OK, nil
}

// PlanTaskWork reads the run's working copy over the wire. An engine that
// has no such door answers "no such method", which is [PlanTaskWork.NoDoor]:
// the work tab draws its absence sentence, the same one it draws for an
// agent that was never given the door.
func (a *Agent) PlanTaskWork(id string) (session.PlanTaskWork, bool) {
	payload, err := a.c.call(nil, MethodPlanTaskWork, PlanTaskArgs{ID: id})
	if err != nil {
		if strings.Contains(err.Error(), "no such method") {
			return session.PlanTaskWork{NoDoor: true}, false
		}
		return session.PlanTaskWork{}, false
	}
	var result PlanTaskWorkResult
	if json.Unmarshal(payload, &result) != nil {
		return session.PlanTaskWork{}, false
	}
	return result.Work, result.OK
}

// OpenPlanTaskWork is an explicit storage reopen, never a background query.
// An older engine retains its original work tab through the read-only fallback.
func (a *Agent) OpenPlanTaskWork(id string) (session.PlanTaskWork, bool) {
	payload, err := a.c.call(nil, MethodOpenPlanTaskWork, PlanTaskArgs{ID: id})
	if err != nil {
		if strings.Contains(err.Error(), "no such method") {
			return a.PlanTaskWork(id)
		}
		return session.PlanTaskWork{Error: err.Error()}, true
	}
	var result PlanTaskWorkResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return session.PlanTaskWork{Error: "could not read the saved working copy response"}, true
	}
	return result.Work, result.OK
}

func (a *Agent) PlanNote(id, text string) error {
	_, err := a.c.call(nil, MethodPlanNote, PlanTextArgs{ID: id, Text: text})
	return err
}

func (a *Agent) PlanPause(id string) error {
	_, err := a.c.call(nil, MethodPlanPause, PlanTaskArgs{ID: id})
	return err
}

func (a *Agent) PlanResume(id string) error {
	_, err := a.c.call(nil, MethodPlanResume, PlanTaskArgs{ID: id})
	return err
}

func (a *Agent) PlanCancel(id string) error {
	_, err := a.c.call(nil, MethodPlanCancel, PlanTaskArgs{ID: id})
	return err
}

func (a *Agent) PlanAmend(id, text string) error {
	_, err := a.c.call(nil, MethodPlanAmend, PlanTextArgs{ID: id, Text: text})
	return err
}

func (a *Agent) PlanPriority(id string, priority int) error {
	_, err := a.c.call(nil, MethodPlanPriority, PlanPriorityArgs{ID: id, Priority: priority})
	return err
}

// PlanRunSummary reads the last engine-side summary; an unavailable link keeps nothing.
func (a *Agent) PlanRunSummary(rootID string) (session.RunPlanSummary, bool) {
	payload, err := a.c.call(nil, MethodPlanRunSummary, PlanRunSummaryArgs{RootID: rootID})
	if err != nil {
		return session.RunPlanSummary{}, false
	}
	var result PlanRunSummaryResult
	if json.Unmarshal(payload, &result) != nil {
		return session.RunPlanSummary{}, false
	}
	return result.Summary, result.OK
}

// RefreshRunSummary asks the engine to refresh within the caller deadline.
func (a *Agent) RefreshRunSummary(ctx context.Context, rootID string, lastLook time.Time) (session.RunPlanSummary, bool) {
	args := RefreshRunSummaryArgs{RootID: rootID, LastLook: lastLook}
	if deadline, ok := ctx.Deadline(); ok {
		args.Budget = time.Until(deadline)
		if args.Budget <= 0 {
			return session.RunPlanSummary{}, false
		}
	}
	payload, err := a.c.call(ctx, MethodRefreshRunSummary, args)
	if err != nil {
		return session.RunPlanSummary{}, false
	}
	var result PlanRunSummaryResult
	if json.Unmarshal(payload, &result) != nil {
		return session.RunPlanSummary{}, false
	}
	return result.Summary, result.OK
}

func (a *Agent) PlanSpend(since time.Time) []session.PlanSpendLine {
	payload, err := a.c.call(nil, MethodPlanSpend, PlanSpendArgs{Since: since})
	if err != nil {
		return nil
	}
	var lines []session.PlanSpendLine
	_ = json.Unmarshal(payload, &lines)
	return lines
}

// RewindAt cuts at one of them. Its error is SHOWN — the mode stays up and
// prints the sentence — so a dead connection lands there like any other refusal.
func (a *Agent) RewindAt(index int) ([]session.DisplayEntry, error) {
	payload, err := a.c.call(nil, MethodRewindAt, index)
	if err != nil {
		return nil, err
	}
	var entries []session.DisplayEntry
	if err := json.Unmarshal(payload, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// THE FOUR STRING GETTERS USED TO SHARE A ROUND TRIP AND NO LONGER MAKE ONE.
// Model, Title, Usage and ContextTokens were each one frame out and one frame
// back, drawn on a status line with no way to report a failure — so the empty
// string was the honest answer to a link that had stopped answering. They read
// the replica now (replica.go), and the failure they used to swallow is the one
// a status line should show anyway: a connection that is gone says so on its own
// row ([Client.LinkNote], [Client.Err]) rather than by drawing a conversation
// with no model.
//
// The engine still SERVES those methods (wire.go, server.go) and must: they are
// the protocol's doors, and nothing here decides what another build asks for.

func (a *Agent) entries(method string, args any) []session.DisplayEntry {
	payload, err := a.c.call(nil, method, args)
	if err != nil {
		return nil
	}
	var entries []session.DisplayEntry
	_ = json.Unmarshal(payload, &entries)
	return entries
}

// ── the streams ─────────────────────────────────────────────────────────────

// stream is one turn's events on their way to the surface.
//
// IT HAS AN UNBOUNDED QUEUE AND A PUMP OF ITS OWN, and that is not an
// optimization — it is what keeps the connection from deadlocking. The surface
// reads events one at a time from its update loop, and that same loop asks
// synchronous getters (Model, Usage, ContextTokens) which are round trips
// waiting on the reader goroutine. If the reader delivered events by blocking on
// the surface's channel, then a loop waiting for a getter's result and a reader
// waiting for the loop to take an event would be waiting for each other for
// ever. So the reader never blocks: it appends, and the pump does the waiting.
//
// The queue's ceiling is a turn's own event count, which is bounded by the turn,
// and the surface drains it continuously. internal/session's own hub hands out
// an UNBUFFERED channel for the same events, so the buffering added here is the
// buffering the wire needs and no more of a promise than the local lane makes.
type stream struct {
	observed     bool
	replayCursor session.ReplayCursor
	mu           sync.Mutex
	wake         *sync.Cond
	queue        []session.Event
	closed       bool
	// forgetFollow releases a follow-up's receipt on the closed frame, before
	// the surface can observe the channel close. Registration uses this same
	// lock, so an early close or a failed take-back cannot resurrect a receipt.
	forgetFollow func()
	out          chan session.Event
	once         sync.Once
	// inWelcome identifies questions already handed to this surface outside
	// the stream. It lasts only as long as this turn's stream does.
	inWelcome map[heldKey]struct{}
	// seen is the highest [Frame.Seq] this stream has QUEUED FOR THE SURFACE,
	// and it is the whole of the replay law stated at the top of this file: an
	// event at or below it has already been drawn once and is dropped. It is
	// also what a redial's [Hello.Resume] cursor carries, so the number the
	// engine resumes from is the number a person actually saw.
	seen uint64
	// count is how many events have been queued for the surface, ever. It is
	// what a resumed stream is watched by (redial.go's [Client.watchTail]),
	// because "has this turn said anything since the link came back" is a
	// question [stream.seen] cannot answer about an engine that does not
	// number its events.
	count uint64
}

func newStream() *stream {
	s := &stream{out: make(chan session.Event)}
	s.wake = sync.NewCond(&s.mu)
	go s.pump()
	return s
}

// events is the channel the surface ranges over.
func (s *stream) events() <-chan session.Event { return s.out }

func (s *stream) keepFollowRef(refs *followRefs, id uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	refs.add(s.out, id)
	s.forgetFollow = func() { refs.take(s.out) }
}

// push queues one encoded event. A payload that will not decode is DROPPED
// rather than fatal: one unreadable line is one lost event, which is the bargain
// wire.go's framing was chosen for.
//
// AND AN EVENT THIS STREAM HAS ALREADY DELIVERED IS DROPPED TOO, which is the
// law the file header states: a replay after a redial overlaps by however much
// the two ends disagree about, and drawing that overlap would repeat a turn's
// text on the screen. Seq zero is an engine that does not number and is always
// delivered — see the header for why that is not a duplicate.
func (s *stream) push(seq uint64, payload json.RawMessage) {
	if len(payload) == 0 {
		return
	}
	var wired EventWire
	if err := json.Unmarshal(payload, &wired); err != nil {
		return
	}
	if seq != 0 {
		s.mu.Lock()
		already := seq <= s.seen
		if !already {
			s.seen = seq
		}
		s.mu.Unlock()
		if already {
			return
		}
	}
	if key, question := heldKeyOf(wired.Event); question {
		s.mu.Lock()
		_, inWelcome := s.inWelcome[key]
		s.mu.Unlock()
		if inWelcome {
			return
		}
	}
	ev := wired.Unwire()
	s.mu.Lock()
	if ev.ReplayCursor.Owner != "" {
		s.replayCursor = ev.ReplayCursor
	}
	ev.ReplayObserved = s.observed
	s.mu.Unlock()
	s.deliver(ev)
}

// cursor is how far the surface got and whether this turn is still open — the
// pair a redial's [Hello.Resume] is made of. A stream that has closed is not
// asked about again: it ended, and the transcript is the authority on a turn
// that ended.
func (s *stream) cursor() (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen, !s.closed
}

// fail puts one error event on the stream — what a turn says when the
// connection under it died.
func (s *stream) fail(err error) {
	s.deliver(session.Event{Kind: session.EventError, Err: err})
}

func (s *stream) deliver(ev session.Event) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.queue = append(s.queue, ev)
	s.count++
	s.mu.Unlock()
	s.wake.Signal()
}

// delivered is how many events this stream has handed the surface.
func (s *stream) delivered() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count
}

// finish is the "closed" frame: no more events, and the channel closes once
// what is queued has been read.
func (s *stream) finish() {
	s.mu.Lock()
	s.closed = true
	if s.forgetFollow != nil {
		s.forgetFollow()
		s.forgetFollow = nil
	}
	s.mu.Unlock()
	s.wake.Signal()
}

func (s *stream) pump() {
	for {
		s.mu.Lock()
		for len(s.queue) == 0 && !s.closed {
			s.wake.Wait()
		}
		if len(s.queue) == 0 {
			s.mu.Unlock()
			s.once.Do(func() { close(s.out) })
			return
		}
		ev := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		s.out <- ev
	}
}

// ── pictures ────────────────────────────────────────────────────────────────

// The two ceilings and the accepted types are internal/session's own
// (image.go), restated here because they are unexported there and because this
// is a SECOND door onto the same limits: a picture that the local lane would
// refuse must be refused here too, with the same words, or the same photo would
// be accepted or refused depending on which machine the engine is on.
//
// STUB: if internal/session ever exports its loader, this should call it instead
// of holding a copy of the numbers.
const (
	maxImageBytes        = 10 << 20
	maxMessageImageBytes = 20 << 20
)

var imageMediaTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
}

// loadImages fills every picture's bytes from this machine's disk, so the whole
// message can travel. It refuses the same two ways internal/session does, and
// checks the size against the stat BEFORE the read for the same reason.
func loadImages(images []session.Image) ([]session.Image, error) {
	loaded := make([]session.Image, 0, len(images))
	total := 0
	for _, image := range images {
		path := strings.TrimSpace(image.Path)
		if path == "" {
			return nil, errors.New("session: image has no path")
		}
		mediaType := strings.TrimSpace(image.MIME)
		if mediaType == "" {
			mediaType = imageMediaTypes[strings.ToLower(filepath.Ext(path))]
		}
		if mediaType == "" {
			return nil, fmt.Errorf("session: %s is not an image this surface can send — png, jpeg, webp and gif are", filepath.Base(path))
		}
		data := image.Bytes
		if data == nil {
			info, err := os.Stat(path)
			if err != nil || info.IsDir() {
				return nil, fmt.Errorf("session: could not read %s", filepath.ToSlash(path))
			}
			if info.Size() > maxImageBytes {
				return nil, oversizeImage(path)
			}
			data, err = os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("session: could not read %s", filepath.ToSlash(path))
			}
		}
		if len(data) > maxImageBytes {
			return nil, oversizeImage(path)
		}
		total += len(data)
		if total > maxMessageImageBytes {
			return nil, fmt.Errorf("session: these images total more than the %dMB a single message may carry — send them across a few messages", maxMessageImageBytes>>20)
		}
		loaded = append(loaded, session.Image{Path: path, MIME: mediaType, Bytes: data})
	}
	return loaded, nil
}

func oversizeImage(path string) error {
	return fmt.Errorf("session: %s is over the %dMB image limit", filepath.ToSlash(path), maxImageBytes>>20)
}

// NeedsPerson reads the pushed conversation state without a round trip.
func (a *Agent) NeedsPerson() bool { return a.c.facts.read().NeedsPerson }

// SealFailing answers for THE MACHINE AT THE OTHER END, off the last fact set it
// stated: the seal watch lives with that machine's seat, so this is a memory
// read of what it said and never a frame on the wire.
func (a *Agent) SealFailing() bool { return a.c.facts.read().Unsealed }

// RenewalStatus reads the far writer's last health update without a network call.
func (a *Agent) RenewalStatus() (time.Time, time.Duration, bool) {
	if state := a.c.facts.read().Renewal; state != nil {
		return state.Since, state.Period, state.Held
	}
	return time.Time{}, 0, false
}

// ReplaceQuestion starts a revised request after retiring the pending turn.
func (a *Agent) ReplaceQuestion(ctx context.Context, answer session.Answer) (<-chan session.Event, error) {
	return a.open(ctx, MethodQuestionReplace, QuestionArgs{Answer: answer})
}

// DeleteConversation runs the engine's checked permanent deletion operation.
func (c *Client) DeleteConversation(file string, choices map[string]string, affected map[string][]string) error {
	_, err := c.call(nil, MethodPlacesDelete, ConversationDeleteArgs{File: file, Choices: choices, Affected: affected})
	return err
}

// DeleteTask deletes one saved task subtree on its owning engine.
func (c *Client) DeleteTask(file, id string) error {
	_, err := c.call(nil, MethodPlacesTaskDelete, TaskDeleteArgs{File: file, ID: id})
	return err
}

// MessageReceiptsKnown distinguishes hosts that can acknowledge plain text
// from earlier composed-image-only hosts. A client checks before sending.
func (a *Agent) MessageReceiptsKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.MessageReceipts })
}

// MessageClientIDsKnown is whether the engine keeps a message's ClientID on its
// own line ([Welcome.MessageClientIDs]). A call that carries one is refused
// before it is sent to an engine that has not said so, because that engine
// would run the words and drop the id without a word.
func (a *Agent) MessageClientIDsKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.MessageClientIDs })
}

// MessageRepeatKnown is whether the holder deduplicates remote sends by device
// and ClientID ([Welcome.MessageRepeat]).
func (a *Agent) MessageRepeatKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.MessageRepeat })
}

// MessageFromKnown is whether the engine keeps who sent a message on the
// person's behalf ([Welcome.MessageFrom]).
func (a *Agent) MessageFromKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.MessageFrom })
}

// refuseUnkeptMarks is the refusal for a message carrying a client id, a
// sender or an attachment source this engine cannot keep, and nil for one that
// carries none or whose engine can.
func (a *Agent) refuseUnkeptMarks(message session.Submission) error {
	if message.ClientID != "" && !a.MessageClientIDsKnown() && !a.MessageRepeatKnown() {
		return errors.New("engine: this engine cannot keep a message's client id; update it before sending")
	}
	if message.From != "" && !a.MessageFromKnown() {
		return errors.New("engine: this engine cannot keep who sent a message; update it before sending")
	}
	for _, attachment := range message.Attachments {
		if attachment.Source != nil && !a.AttachmentSourcesKnown() {
			return errors.New("engine: this engine cannot keep an attachment's recorded source; update it before sending")
		}
	}
	return nil
}

// AttachmentSourcesKnown is whether the engine keeps an attachment's recorded
// source ([Welcome.AttachmentSources]). A call that carries one is refused
// before it is sent to an engine that has not said so.
func (a *Agent) AttachmentSourcesKnown() bool {
	return a.welcomeSays(func(w Welcome) bool { return w.AttachmentSources })
}

// WriterChanges lets an off-loop send wait for the writer's next pushed state.
// It uses existing facts and adds neither a request nor a wire field.
func (a *Agent) WriterChanges() <-chan struct{} { return a.c.facts.changes() }

// LocalDurable is a receipt from the engine after its local close succeeded.
func (a *Agent) LocalDurable() bool { a.c.mu.Lock(); defer a.c.mu.Unlock(); return a.c.localSaved }

// SavingReceipts reports the two-way capability agreed in this connection's hello.
func (a *Agent) SavingReceipts() bool { return a.c.Welcome().LocalSavingReceipts }

// TakeSavingNotices also claims live sentences the window has not displayed.
// The wire reader queues them before the closing reply, so they cannot arrive
// after a successful close has handed this report to the restored terminal.
func (a *Agent) TakeSavingNotices() []string {
	a.c.mu.Lock()
	defer a.c.mu.Unlock()
	lines := append(a.c.liveSavingNotices, a.c.savingNotices...)
	a.c.liveSavingNotices = nil
	a.c.savingNotices = nil
	return lines
}

func (c *Client) keepSavingNotices(lines []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.savingNotices = append(c.savingNotices, lines...)
}

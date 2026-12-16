package run

// A PROGRAM CODEAF CARRIES IS ONE MORE WORKER KIND. A program that does a
// whole task on its own — senior-dev first (internal/delegate,
// the implementation) — is seated on a task exactly where the
// bash worker is: it reads the same context for its limits, banks its dollars
// into the same account, publishes the same live step, appends to the same
// trajectory, and comes home with the same Report. Nothing above the factory
// knows which kind ran.
//
// What differs is inside: there is no model turn here. The program runs as a
// child process of codeaf's own executable (`codeaf <name> run --json …`) in
// the run's folder (for a program that edits files, the person's folder itself,
// readied by internal/session's PrepareProgramFolder), its stdout is the
// records, and its terminal record is the ending. Every stage, step and ending
// is written to the task's action log (delegate.ActionsFile) the moment it is
// received, which is what the task page draws the program's work from; its
// `step` records are also what enter the trajectory, so the task page's step
// count is what the program said it did and not how many phases it announced;
// and the live step names the step of the program's process it is in.
//
// ── ITS ONLY ROAD TO A MODEL IS THIS RUN'S MODEL API ────────────────────────
//
// Before the program starts, the worker opens the run's model API
// (internal/provider/modelapi) on this machine's loopback and hands the child
// its address and token and nothing else (delegate.ChildEnv): no provider key
// is inherited by the program, and its model-written shell loses the loopback token.
// Every call it makes goes through the conversation's own
// completer, is refused at the run's dollar ceiling before it is made, and is
// written to the task's conversation log as one turn. The API is closed the
// moment the program has exited, and the token dies with it.
//
// ── MONEY IS METERED BY THE API, NEVER REPORTED BY THE PROGRAM ──────────────
//
// Each call's price reaches four books as it is metered ([delegateMeter]):
// the conversation's own, which folds the call whole — tokens, model and
// dollars — without writing a ledger row of its own (internal/session's
// beltFold); the run's live bank, which the supervisor holds to the ceiling;
// the task's spend rows, one per call, which the task page draws; and this
// machine's spending ledger, one row per call, exactly once, filed under the
// conversation and the task.
// The program's terminal record may still carry its own reading of what it
// spent; that figure is kept on the record and never banked.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/delegate"
	"github.com/Agent-Field/codeaf/internal/gitidentity"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
	"github.com/Agent-Field/codeaf/internal/plandb"
	"github.com/Agent-Field/codeaf/internal/provider/modelapi"
	"github.com/Agent-Field/codeaf/internal/roles"
	"github.com/Agent-Field/codeaf/internal/session"
)

// delegateStderrName is the file a delegate's stderr is kept in, in the task's
// own record folder beside the trajectory, because stderr is where a program
// says why it could not start and a person opening the task should find it.
const delegateStderrName = "delegate-stderr.log"

// DelegateWorker runs one program as the worker of one task.
type DelegateWorker struct {
	store     *plandb.Store
	workspace string
	program   delegate.Delegate
	setup     DelegateSetup
	// cost and elapsed are the run's ceilings, handed to the program on its
	// command line so it cuts itself before the run has to. They are the
	// factory's copy of the run's Limits: the supervisor enforces the same two
	// from outside whatever the program does with them, and the model API
	// refuses a call made past the dollar one.
	cost    float64
	elapsed time.Duration
}

// DelegateSetup is how a delegated run starts its program's process and serves
// it models.
type DelegateSetup struct {
	// Exe is codeaf's own executable, which the program runs as. Empty is this
	// process's own; a test names a script that speaks the records.
	Exe string
	// Grace overrides the launch's SIGTERM grace, for a test.
	Grace time.Duration
	// CompleterFor answers the funnel a call on a model goes out through: the
	// conversation's own completer (session.RunSpec.CompleterFor), so a
	// program's calls take the road the conversation's own do. Nil is a run
	// with no model road, whose API answers every call with that sentence.
	CompleterFor func(model string) session.Completer
	// Serves answers whether this conversation's services can take a call on a
	// model (session.RunSpec.Serves); nil answers yes for every model.
	Serves func(model string) bool
	// ModelPrice is the known per-token price for reserving model API calls.
	ModelPrice func(model string) (input, output float64, known bool)
	// Seat is the run's own work seat ([WorkSeat]): the model a call is
	// answered on when the one the program asked for cannot be reached here.
	Seat string
	// Ledger is the spending ledger the calls are written to. Empty is this
	// machine's own (session.UsageLedgerPath); a test names a file of its own.
	Ledger string
	// Keepalive overrides the model API's keepalive interval, for a test.
	Keepalive time.Duration
	// AuthKeySource names the safe credential source for the served model,
	// so a connected provider never borrows the default provider's explanation.
	AuthKeySource func(model string) string
	// PlainFolder says the program works in its folder without git
	// (session.RunSpec.PlainFolder), so the program's line carries its own
	// flags for that (delegate.Delegate.PlainFolder).
	PlainFolder bool
	// IgnoredFile is the run's start-time ignore list, and InputsFile the
	// untracked files copied into its copy with their fingerprints
	// (session.ProgramFolder.InputsFile). Both are passed to the child, whose
	// recorder keeps both out of every tree it records.
	IgnoredFile string
	InputsFile  string
	// BriefNote is the line the program's brief opens with when it works in a
	// copy of the person's repository (session.ProgramFolder.BriefNote): where
	// the copy is. Empty for a folder worked in itself.
	BriefNote string
	// Hold is the file the run's hold on the program's folder is taken on
	// (session.ProgramFolder.Hold), handed to the program's process so the
	// folder stays held until it has gone ([delegate.HoldEnv]). Nil hands none.
	Hold *os.File
	// Crew is the conversation's crew (session.RunSpec.Crew), which the
	// program's line carries in its own flags (delegate.Delegate.CrewFlags) so
	// it works on the models the person chose. Zero leaves it to its own.
	Crew delegate.Crew
	// Conversation is the id of the conversation the run belongs to
	// (session.RunSpec.Conversation), which every ledger row the program's
	// calls write names as its Root and its Session, beside the task's id, so
	// the conversation's spend and the spending page can say whose money it
	// was. Empty leaves the rows naming no conversation.
	Conversation string
	// OnCharge is told every priced call as it is metered
	// (session.RunSpec.OnCharge), for the conversation to fold the call's
	// tokens, model and dollars into its own books. Nil tells nobody.
	OnCharge func(session.RunCharge)
}

// NewDelegateWorker builds the worker. cost and elapsed are the run's
// ceilings, zero for none.
func NewDelegateWorker(store *plandb.Store, workspace string, program delegate.Delegate, setup DelegateSetup, cost float64, elapsed time.Duration) *DelegateWorker {
	return &DelegateWorker{store: store, workspace: workspace, program: program, setup: setup, cost: cost, elapsed: elapsed}
}

// DelegateFactory is the run's WorkerFactory for a delegated run: the root task
// is the program's, and every other task the run seats — the review round's
// check, and nothing else, because a delegated run is a run of one task —
// falls to the factory it wraps, which is the crew's.
func DelegateFactory(store *plandb.Store, workspace string, program delegate.Delegate, setup DelegateSetup, limits Limits, rest WorkerFactory) WorkerFactory {
	return func(task plandb.Task) Worker {
		if task.ID == store.RootID() {
			return NewDelegateWorker(store, workspace, program, setup, limits.CostUSD, limits.Elapsed)
		}
		if rest == nil {
			return nil
		}
		return rest(task)
	}
}

// delegateSink is the delegate.Sink one run of the worker hands the launch: it
// turns the stream into the store's live step, the trajectory's step lines and
// the program record the task page reads. Its methods run on the reader's
// goroutine and none of them waits on anything but the store's own lock.
type delegateSink struct {
	worker   *DelegateWorker
	taskID   string
	storeDir string
	taskDir  string
	name     string
	steps    int
	lastErr  error
	terminal *delegate.Terminal
	// stop ends the program early, and mismatch says why: the child spoke
	// another protocol than this build's, which means codeaf was rebuilt while
	// this conversation's engine was running and its child is the new build.
	stop     context.CancelFunc
	mismatch string
	// record is the program record as this run has written it so far: the
	// name, the ceiling and the instant the process was started, and the
	// stages once the hello has named them. It is kept here because the record
	// is written whole, twice — at the hello and when the process is gone — and
	// the second write must carry what the first one said.
	record delegate.ProgramRecord
	// reader is the program's own reader of its action log
	// (delegate.Delegate.Reader), told every record in the order it arrives, so
	// the live step can name the step of the program's process the record
	// served; stepped is whether any record has named one yet, and step the
	// word the live step reads now, which a record naming the same step again
	// does not write twice.
	reader  delegate.ActionReader
	stepped bool
	step    string
	// inboxPath is the listening program's inbox (delegate's inbox.go), empty
	// for a program that does not listen. ctx bounds the forwarding that feeds
	// it, and the rest is what the forwarding and the program's receipts share.
	inboxPath string
	ctx       context.Context
	inboxMu   sync.Mutex
	sent      map[string]bool
	had       map[string]bool
	closedWhy string
	// forwarding closes when the forwarding loop has returned, nil while it
	// was never started.
	forwarding chan struct{}
}

// remember writes one received record to the task's action log, stamped with
// the moment it arrived, and moves the live step to the step it served.
//
// THE LOG IS A RECORD, SO A DISK THAT REFUSES IT COSTS THE PAGE AND NEVER THE
// RUN, as the program record's does; and a child of ANOTHER BUILD is not this
// run's program, so nothing it says is written down as the program's.
func (s *delegateSink) remember(action delegate.Action) {
	if s.mismatch != "" {
		return
	}
	if strings.TrimSpace(s.taskDir) != "" {
		action.Launch = s.record.Launch
		_ = delegate.AppendAction(s.taskDir, action)
	}
	s.live(action)
}

// live moves the live step for one received record.
//
// THE LIVE STEP IS THE STEP OF THE PROGRAM'S PROCESS IT IS IN, numbered after
// the last step recorded, so the row reads "senior-dev: explore" while the
// program explores and the count on the row stays the steps'. The step is the
// one the program's own reader of its log names for the record
// (delegate.Delegate.Present) — a stage can name one as well as a step — and a
// record that names none leaves the word standing.
//
// BEFORE ANY RECORD HAS NAMED A STEP, A STAGE IS SHOWN IN THE PROGRAM'S WORDS
// FOR A PERSON, NOT ITS STAGE'S NAME. A program that says what a person should
// read for its stages (delegate.Delegate's StageWords) is shown that word and
// no status beside it — a status is its machinery too — and a stage it gave no
// word keeps the word already shown. Only a program that said nothing is shown
// its own names, as it spelled them.
func (s *delegateSink) live(action delegate.Action) {
	if s.reader == nil {
		s.reader = s.worker.program.Reader()
	}
	if shown, ok := s.reader(action); ok && strings.TrimSpace(shown.Step) != "" {
		s.stepped = true
		if word := strings.TrimSpace(shown.Step); word != s.step {
			s.step = word
			_ = s.worker.store.SetLive(s.taskID, s.steps+1, s.name+": "+word)
		}
		return
	}
	if action.Kind != delegate.ActionStage || s.stepped {
		return
	}
	label := s.name + ": " + action.Stage
	if words := s.worker.program.StageWords; words != nil {
		word := strings.TrimSpace(words[action.Stage])
		if word == "" {
			return
		}
		label = s.name + ": " + word
	} else if action.Status != "" {
		label += " · " + action.Status
	}
	_ = s.worker.store.SetLive(s.taskID, s.steps+1, label)
}

func (s *delegateSink) Hello(h delegate.Hello) {
	if h.Protocol == delegate.ProtocolVersion {
		// THE PAGE LEARNS WHOSE CONVERSATION IT IS DRAWING, the stages the
		// program will move through and the ceiling its spend is read against,
		// the moment the program says hello — and keeps knowing after the run.
		// It is a record, so a disk that refuses it costs the page its heading
		// and never the run.
		s.record.Stages = h.Stages
		// A PROGRAM THAT SAYS IT LISTENS, STARTED WITH AN INBOX, IS FED ONE.
		// Its record says so, which is what the conversation and the page read
		// before they offer to send it words.
		if h.Listening() && s.inboxPath != "" && s.forwarding == nil {
			s.record.Listening = true
			s.forwarding = make(chan struct{})
			go func() {
				defer close(s.forwarding)
				s.forward()
			}()
		}
		_ = delegate.WriteProgram(s.taskDir, s.record)
		return
	}
	// TWO BUILDS, ONE RUN. Nothing a newer child writes can be trusted to mean
	// what this parent reads it as, so the run is stopped before it spends and
	// the person is told the one thing that fixes it.
	s.mismatch = fmt.Sprintf("%s speaks record protocol version %d, but codeaf reads version %d; restart codeaf to run %s",
		s.name, h.Protocol, delegate.ProtocolVersion, s.name)
	if s.stop != nil {
		s.stop()
	}
}

func (s *delegateSink) Stage(record delegate.StageRecord) {
	s.remember(delegate.StageAction(time.Now(), record))
	// THE MODELS THE PROGRAM SAYS IT RUNS ON go on its record the moment it
	// says them, for the task's page to name ([delegate.StageRecord.Models]).
	// A child of another build is not this run's program ([delegateSink.Hello]).
	if s.mismatch == "" && s.record.Heard(record) {
		_ = delegate.WriteProgram(s.taskDir, s.record)
	}
}

func (s *delegateSink) Step(record delegate.StepRecord) {
	if s.mismatch != "" {
		return
	}
	s.steps++
	if err := appendTrajectory(s.storeDir, s.taskID, Step{
		Kind:        trajectoryStepKind,
		Step:        s.steps,
		Command:     record.Command,
		Observation: observationHead(record.Observation),
	}); err != nil && s.lastErr == nil {
		s.lastErr = err
	}
	s.remember(delegate.StepAction(time.Now(), record))
}

// forward copies the task's notes into the listening program's inbox as they
// are written, until the program stops reading or the run ends.
//
// A NOTE IS SENT ONCE AND HAD ONLY WHEN THE PROGRAM SAYS SO. Sent is this
// loop's own mark, so a note is appended once; had is the program's receipt
// ([delegateSink.Heard]), written to the trajectory the way a bash worker
// writes the notes it was handed, so a later worker of the same task does not
// hand them over again. Notes the task already had before this run are skipped.
//
// EACH TICK READS ONE PAGE FROM WHERE THE LOOP HAS PUBLISHED UP TO
// ([taskInbox]), never the task's oldest two hundred: a task whose first two
// hundred had all been sent never sent the two-hundred-first. That position is
// a PUBLICATION position and never a receipt: it moves past a note once the
// inbox took it (or refused its words), and the note is had only when the
// program says it heard it.
func (s *delegateSink) forward() {
	tick := time.NewTicker(inboxPoll)
	defer tick.Stop()
	f := s.newForwarding(s.worker.store)
	for {
		s.inboxMu.Lock()
		closed := s.closedWhy != ""
		s.inboxMu.Unlock()
		if closed {
			return
		}
		s.forwardOnce(f)
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// inboxForwarding is the forwarding loop's own state: where it has published up
// to, and the notes whose words the inbox refused.
type inboxForwarding struct {
	inbox    *taskInbox
	rejected map[string]bool
}

func (s *delegateSink) newForwarding(pages notePager) *inboxForwarding {
	return &inboxForwarding{inbox: newTaskInbox(pages, s.taskID), rejected: map[string]bool{}}
}

// forwardOnce is one tick's decision: ONE page of the task's notes after the
// loop's position, each published to the inbox in order.
//
// The program's own words, the notes already sent or heard, and the ones
// whose words the inbox refused are passed by BEFORE the batch bound, so the
// program's reports cannot occupy every delivery and starve later direction.
// The marks are read under their lock one note at a time, rather than copied
// whole every tick.
//
// A BUSY OR FAILED READ, OR A NOTE TOO LARGE TO READ, PUBLISHES NOTHING AND
// MOVES NOTHING: the next tick asks again from the same place, and a note too
// large to read holds the notes after it for as long as it is in the store —
// nothing in the product edits or deletes one note, so only the task's removal
// or a hand edit clears it ([taskInbox.next]). The position moves only past
// notes the inbox took or refused for their words.
func (s *delegateSink) forwardOnce(f *inboxForwarding) {
	skip := func(note plandb.NoteEnvelope) bool {
		if f.rejected[note.ID] || strings.TrimSpace(note.Agent) == s.name {
			return true
		}
		s.inboxMu.Lock()
		done := s.sent[note.ID] || s.had[note.ID]
		s.inboxMu.Unlock()
		return done
	}
	batch, err := f.inbox.next(s.ctx, notesPerDelivery, skip)
	if err != nil {
		return
	}
	for _, note := range batch.notes {
		// REGISTER THE SEND BEFORE PUBLISHING THE LINE. A child can save and
		// receipt it before AppendInbox returns, and that receipt must already
		// have a sent mark to pair with.
		s.inboxMu.Lock()
		s.sent[note.ID] = true
		s.inboxMu.Unlock()
		if err := delegate.AppendInbox(s.inboxPath, delegate.Message{ID: note.ID, From: messageFrom(note), Text: note.Body}); err != nil {
			s.inboxMu.Lock()
			delete(s.sent, note.ID)
			s.inboxMu.Unlock()
			// Words the inbox cannot carry stay unread for the report, but
			// cannot block later direction; an I/O failure waits for the next
			// tick instead, and the position does not move.
			if errors.Is(err, delegate.ErrInboxMessage) {
				f.rejected[note.ID] = true
				continue
			}
			return
		}
	}
	f.inbox.settle(batch)
}

// endForwarding stops the forwarding loop and waits for it to return.
func (s *delegateSink) endForwarding() {
	if s.stop != nil {
		s.stop()
	}
	if s.forwarding != nil {
		<-s.forwarding
	}
}

// inboxPoll is how often a listening program's notes are looked for.
var inboxPoll = time.Second

// messageFrom is who a note is from, as a program is told it.
func messageFrom(note plandb.NoteEnvelope) string {
	switch {
	case note.From == plandb.NoteFromPerson:
		return delegate.FromPerson
	case strings.TrimSpace(note.Agent) == plandb.NoteAgentChat:
		return delegate.FromConversation
	}
	return delegate.FromWorker
}

// reportUnheard leaves one note on a listening program's task naming the
// messages it never said it heard, once the program is gone.
//
// A MESSAGE THE PROGRAM NEVER READ IS SAID NOT TO HAVE BEEN READ. The box that
// sent it said the program reads it before its next model call, and a message
// that arrives during the call that hands the work in has no next call: the
// inbox closes with the hand-in, and the words were never before the model.
// Without this the page would show the message and nothing after it, which
// reads as though it were taken.
func (s *delegateSink) reportUnheard() {
	s.reportUnheardFrom(s.worker.store)
}

// reportUnheardFrom is [delegateSink.reportUnheard] reading through the pager
// it is handed, so a test can make the read meet a busy store.
//
// IT WALKS THE TASK'S NOTES A PAGE AT A TIME, not the oldest two hundred, so a
// message after the two-hundredth that was never heard is named like any
// other. THE WALK IS ONE SYNCHRONOUS CALL UNDER ONE DEADLINE
// ([unheardCheckMost]) and at most [unheardPagesMost] pages; nothing outlives
// it and nothing retries. Its context is the run's without the run's own
// cancellation, because a program a cut stopped is exactly the one whose
// unread messages need naming — the deadline is what bounds it.
//
// A WALK THAT DID NOT REACH THE TASK'S LAST NOTE SAYS SO. The page bound, the
// deadline, a busy store, a note too large to read or any other failure ends
// it, and the report then names what it found and says the rest could not be
// checked, once. It never reads as a complete account and never counts
// messages it did not see.
func (s *delegateSink) reportUnheardFrom(pages notePager) {
	if !s.record.Listening {
		return
	}
	s.inboxMu.Lock()
	had := make(map[string]bool, len(s.had))
	for id := range s.had {
		had[id] = true
	}
	why := s.closedWhy
	s.inboxMu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), unheardCheckMost)
	defer cancel()
	// unheard keeps only the quotes the report has room for, and total counts
	// every unheard message found, so a long walk holds a report's worth of
	// words and a number, never every message it passed.
	var unheard []string
	var cut error
	total, kept := 0, 0
	unspoken := func(note plandb.NoteEnvelope) bool {
		spoken := note.From == plandb.NoteFromPerson || strings.TrimSpace(note.Agent) == plandb.NoteAgentChat
		return !spoken || had[note.ID]
	}
	walk := newTaskInbox(pages, s.taskID)
	for read := 0; ; read++ {
		if read == unheardPagesMost {
			cut = errUnheardWalkBound
			break
		}
		batch, err := walk.next(ctx, plandb.NotePageMax, unspoken)
		if err != nil {
			cut = err
			break
		}
		for _, note := range batch.notes {
			quote := "“" + unheardExcerpt(strings.TrimSpace(note.Body)) + "”"
			total++
			if kept+1+len(quote) <= unheardReportMost {
				unheard = append(unheard, quote)
				kept += 1 + len(quote)
			}
		}
		walk.settle(batch)
		if batch.end {
			break
		}
	}
	if why == "" {
		why = "it ended"
	}
	if total == 0 {
		if cut == nil {
			return
		}
		s.leaveUnheardReport(fmt.Sprintf("%s may not have read every message before it stopped reading (%s): its notes could not all be checked (%s).",
			unheardExcerpt(s.name), unheardExcerpt(why), unheardCutReason(cut)))
		return
	}
	body := fmt.Sprintf("%s did not read %s before it stopped reading (%s):",
		unheardExcerpt(s.name), map[bool]string{true: "this", false: "these"}[total == 1 && cut == nil], unheardExcerpt(why))
	var rest string
	if cut != nil {
		rest = fmt.Sprintf(" … the rest of the task's notes could not be checked (%s).", unheardCutReason(cut))
	}
	// more is the count of found messages the report had no room to quote;
	// after a cut it is a floor, and it says so.
	more := func(n int) string {
		floor := ""
		if cut != nil {
			floor = "at least "
		}
		if n == 1 && cut == nil {
			return " … 1 more message was not read."
		}
		return fmt.Sprintf(" … %s%d more messages were not read.", floor, n)
	}
	said := 0
	for _, quote := range unheard {
		if len(body)+1+len(quote)+len(more(total-said))+len(rest) > unheardReportMost {
			break
		}
		body += " " + quote
		said++
	}
	if said < total {
		body += more(total - said)
	}
	s.leaveUnheardReport(body + rest)
}

// leaveUnheardReport writes the unread report on the task. The report is the
// worker's own, so no later worker of the task is handed it as a message.
func (s *delegateSink) leaveUnheardReport(body string) {
	if note, err := s.worker.store.AddNote(s.taskID, s.name, body); err == nil {
		_ = appendTrajectory(s.storeDir, s.taskID, Step{Kind: trajectoryNotesKind, Notes: []string{note.ID}})
	}
}

// Unread reports quote enough to identify each message, with room below the
// store's 32 KiB note cap for the sentence and a count of omitted messages.
const (
	unheardExcerptMost = 300
	unheardReportMost  = 30 << 10
)

// unheardPagesMost is how many pages the unread report's walk may read, and
// unheardCheckMost the one deadline the whole walk runs under. A page examines
// at most [notesExaminedPerDecision] notes; a walk either bound stops says it
// stopped ([delegateSink.reportUnheardFrom]).
const (
	unheardPagesMost = 20
	unheardCheckMost = 2 * time.Second
)

// errUnheardWalkBound is how a walk the bound cut short is named in the report.
var errUnheardWalkBound = errors.New("the task has more notes than one check reads")

// unheardCutReason is why the unread report's walk stopped, in the words a
// person reads on the task's page; anything unnamed is its own bounded text.
func unheardCutReason(err error) string {
	switch {
	case errors.Is(err, plandb.ErrNoteBusy):
		return "the plan was busy"
	case errors.Is(err, context.DeadlineExceeded):
		return "the check ran out of time"
	case errors.Is(err, plandb.ErrNoteTooLarge):
		return "a message there is too large to read: " + unheardExcerpt(err.Error())
	}
	return unheardExcerpt(err.Error())
}

// unheardExcerpt cuts on a rune boundary so a saved quote keeps readable words.
func unheardExcerpt(text string) string {
	runes := []rune(text)
	if len(runes) > unheardExcerptMost {
		return string(runes[:unheardExcerptMost]) + "…"
	}
	return text
}

// Heard is the program's receipt for messages it put before its model.
func (s *delegateSink) Heard(ids []string) {
	s.inboxMu.Lock()
	var fresh []string
	for _, id := range ids {
		if s.sent[id] && !s.had[id] {
			s.had[id] = true
			fresh = append(fresh, id)
		}
	}
	s.inboxMu.Unlock()
	if len(fresh) > 0 {
		_ = appendTrajectory(s.storeDir, s.taskID, Step{Kind: trajectoryNotesKind, Notes: fresh})
	}
}

// InboxClosed is the program saying it reads no more messages.
func (s *delegateSink) InboxClosed(reason string) {
	if strings.TrimSpace(reason) == "" {
		reason = "it reads no more messages"
	}
	s.inboxMu.Lock()
	s.closedWhy = reason
	s.inboxMu.Unlock()
	s.record.InboxClosed = reason
	_ = delegate.WriteProgram(s.taskDir, s.record)
}

func (s *delegateSink) Terminal(t delegate.Terminal) {
	s.terminal = &t
	s.remember(delegate.EndAction(time.Now(), t))
}

// delegateMeter is where the run's model API tells each charge as it is
// metered: the conversation's books, the run's live bank, the task's spend
// row, and the machine's spending ledger. It is called one charge at a time,
// in order.
type delegateMeter struct {
	ctx       context.Context
	store     *plandb.Store
	taskID    string
	taskDir   string
	role      string
	name      string
	workspace string
	ledger    string
	// conversation is the conversation the run belongs to, stamped on every
	// ledger row; onCharge folds each call into that conversation's books.
	conversation string
	onCharge     func(session.RunCharge)
	tokensIn     atomic.Int64
	tokensOut    atomic.Int64
	tokensCached atomic.Int64
}

// bank books one charge in all four places.
//
// THE CONVERSATION HEARS FIRST, BEFORE THE RUN'S BANK MOVES. The conversation
// folds each call whole — its tokens, its model, its dollars — as it is
// metered, and also folds whatever the run's total says it has not yet heard
// of (internal/session's beltFold); telling it the call before the total that
// holds the call is what keeps one dollar from being folded twice.
//
// THE LEDGER ROW IS WRITTEN HERE AND ONLY HERE. The conversation's fold writes
// no ledger row, exactly as it does for a bash worker whose own session wrote
// the rows — so each of the program's calls is on this machine's spending
// ledger once. The row is the worker seat's, because the program sits where
// the run's worker would, and it names whose work it was the way a task
// node's row does ([session.UsageLine.Root]): the conversation as its Root and
// its Session, the task as its Task. A row that named none of them was money
// the conversation's receipt and the spending page could not place — 94.9% of
// one day's spend on 2026-09-23 was senior-dev calls filed under nobody.
func (m *delegateMeter) bank(charge modelapi.Charge) {
	m.tokensIn.Add(int64(charge.TokensIn))
	m.tokensOut.Add(int64(charge.TokensOut))
	m.tokensCached.Add(int64(charge.Cached))
	if m.onCharge != nil {
		m.onCharge(session.RunCharge{
			Model: charge.Model, TokensIn: charge.TokensIn, TokensOut: charge.TokensOut,
			Cached: charge.Cached, USD: charge.CostUSD,
		})
	}
	bankSpend(m.ctx, charge.Spent)
	if err := m.store.AddSpend(m.taskID, m.name, m.role, charge.CostUSD, charge.TokensIn, charge.TokensOut); err != nil {
		m.unstored(charge, err)
	}
	line := m.stamp(session.UsageLine{
		Model: charge.Model, ModelRequested: charge.Requested, Calls: 1, Input: charge.TokensIn, Output: charge.TokensOut, CacheRead: charge.Cached, USD: charge.CostUSD,
		Reconciled: charge.Late,
	})
	session.RecordUsage(m.ledgerPath(), session.TagUsage(line, roles.RoleWorker, session.SeatWorker))
}

// unbilled keeps a call nobody could price on the ledger as the marker it is,
// with no invented money, filed under the same work as every priced row.
func (m *delegateMeter) unbilled(model string) {
	session.RecordUnbilledCall(m.ledgerPath(), session.TagUsage(m.stamp(session.UsageLine{Model: model}), roles.RoleWorker, session.SeatWorker))
}

// stamp names whose work a ledger row is: the workspace it was spent against,
// the task, and the conversation the task belongs to.
func (m *delegateMeter) stamp(line session.UsageLine) session.UsageLine {
	line.Workspace = m.workspace
	line.Task = strings.TrimPrefix(strings.TrimSpace(m.taskID), "t-")
	if conversation := strings.TrimSpace(m.conversation); conversation != "" {
		line.Root, line.Session = conversation, conversation
	}
	return line
}

// unstored says, in the task's own record folder, that a charge could not be
// written to the task's spend rows.
//
// A SPEND ROW THE STORE REFUSED IS NOT DROPPED IN SILENCE. The machine's
// ledger and the conversation's books already hold the charge, but the task
// page's figure is read from these rows, so a refusal makes the page read
// short; the line in delegate-stderr.log is where a person asking why finds
// the answer. It is written only after the model API has closed — a receipt
// that outlived even its wait, arriving after the program's process is gone —
// or on a store that failed outright, so it never interleaves with the
// program's own stderr.
func (m *delegateMeter) unstored(charge modelapi.Charge, err error) {
	if strings.TrimSpace(m.taskDir) == "" {
		return
	}
	file, openErr := os.OpenFile(filepath.Join(m.taskDir, delegateStderrName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if openErr != nil {
		return
	}
	defer file.Close()
	model := strings.TrimSpace(charge.Model)
	if model == "" {
		model = "a model"
	}
	_, _ = fmt.Fprintf(file, "codeaf: a charge of $%.6f for a call on %s is not in this task's spend rows, because the task's record refused it (%v); the machine's spending ledger has it\n",
		charge.CostUSD, model, err)
}

func (m *delegateMeter) ledgerPath() string {
	if strings.TrimSpace(m.ledger) != "" {
		return m.ledger
	}
	return session.UsageLedgerPath()
}

// Run starts the program and reads it to its ending. The Report's Result is
// the ending in words a person reads; Steps is what the program said it did;
// USD is what the model API metered, and nothing the program said about it.
func (w *DelegateWorker) Run(ctx context.Context, task plandb.Task) (Report, error) {
	storeDir := filepath.Dir(w.store.Path())
	taskDir := plandb.TaskDir(storeDir, task.ID)
	if err := appendTrajectory(storeDir, task.ID, Step{Kind: trajectoryBeginKind, ExitsRecorded: true}); err != nil {
		return Report{}, fmt.Errorf("stamp the trajectory opening line: %w", err)
	}
	// THE PROGRAM'S OWN CLOCK: the instant its process was started and the
	// instant it was gone, both zero on every road out of here that never
	// started one. The ending line carries them, so the trajectory holds the
	// same pair the program record does.
	var started, ended time.Time
	end := func(steps int, reason, result string) {
		_ = appendTrajectory(storeDir, task.ID, Step{
			Kind: trajectoryEndKind, ExitsRecorded: true, Steps: steps, Result: result, Reason: reason,
			StartedAt: started, EndedAt: ended,
		})
	}
	exe := w.setup.Exe
	if exe == "" {
		self, err := os.Executable()
		if err != nil {
			reason := fmt.Sprintf("find codeaf's own executable to run %s: %v", w.program.Name, err)
			end(0, reason, "")
			return Report{}, errors.New(reason)
		}
		exe = self
	}
	role, err := w.store.RoleOf(task.ID)
	if err != nil {
		role = plandb.RoleWork
	}
	meter := &delegateMeter{
		ctx: ctx, store: w.store, taskID: task.ID, taskDir: taskDir, role: role,
		// The spend row's "model" column carries the program's name, because
		// that is what spent the money; the ledger row names the model that
		// answered.
		name:      "delegate/" + w.program.Name,
		workspace: w.workspace, ledger: w.setup.Ledger,
		conversation: w.setup.Conversation, onCharge: w.setup.OnCharge,
	}
	// THIS LAUNCH'S IDENTITY IS DRAWN BEFORE ANYTHING OF IT IS WRITTEN: the
	// model API stamps it on every turn, the sink on every line of the action
	// log, the record carries it, and the process's descendants are marked
	// with it (delegate.Launch.Marker). It is what a reader ties a line to this
	// process by — never the time a line was received.
	launch := delegate.NewLaunch()
	api, err := modelapi.Open(modelapi.Config{
		TaskDir:      taskDir,
		Launch:       launch,
		CompleterFor: w.completerFor(),
		Serves:       w.setup.Serves,
		ModelPrice:   w.setup.ModelPrice,
		Seat:         w.setup.Seat,
		Ceiling:      w.cost,
		Bank:         meter.bank,
		Unbilled:     meter.unbilled,
		// NOBODY IS READING THE PROGRAM'S CALLS AS THEY ARRIVE: it is a task's
		// worker, and the person is in their conversation or away from it.
		Role:          lanes.RoleLeafUnattended,
		Node:          w.program.Name,
		Keepalive:     w.setup.Keepalive,
		AuthKeySource: w.setup.AuthKeySource,
	})
	if err != nil {
		reason := fmt.Sprintf("open %s's model API: %v", w.program.Name, err)
		end(0, reason, "")
		return Report{}, errors.New(reason)
	}
	// THE TOKEN DIES WITH THE RUN, on every path out of this function; the
	// ordinary path closes it the moment the program has exited, below.
	defer func() { _ = api.Close() }()

	launchCtx, stop := context.WithCancel(ctx)
	defer stop()
	sink := &delegateSink{worker: w, taskID: task.ID, storeDir: storeDir, taskDir: taskDir, name: w.program.Name, stop: stop,
		record: delegate.ProgramRecord{Name: w.program.Name, CeilingUSD: w.cost, Launch: launch},
		ctx:    launchCtx, sent: map[string]bool{}, had: notesAlreadyHad(storeDir, task.ID)}
	// NO RECORD BEFORE HELLO ON A NORMAL LAUNCH. A task folder outlives its
	// process, so remove the previous run's listening state before a new child
	// starts. If removal fails, replace it so stale refusals cannot survive.
	if err := os.Remove(filepath.Join(taskDir, delegate.ProgramFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = delegate.WriteProgram(taskDir, sink.record)
	}
	// THE LAUNCH'S FIRST LINE IS WRITTEN BEFORE ITS PROCESS IS STARTED, so every
	// line this process is the cause of lands after it, and a reader looking
	// back from the end of the log knows where this launch's lines begin
	// (delegate.ActionStart). A disk that refuses it costs that knowledge and
	// never the run.
	if launch != "" && strings.TrimSpace(taskDir) != "" {
		_ = delegate.AppendAction(taskDir, delegate.StartAction(time.Now(), launch))
	}
	childEnv := append(delegate.ChildEnv(api.API()), "SENIOR_DEV_IGNORED_AT_START="+w.setup.IgnoredFile,
		gitidentity.InputsEnv+"="+w.setup.InputsFile)
	// THE TASK'S FOLDER IS THE PROGRAM'S RECORD FOLDER: a program that answers
	// with a report leaves the report there, beside its conversation and its
	// actions, rather than in the person's folder.
	childEnv = append(childEnv, delegate.RecordsEnv(taskDir)...)
	// THE INBOX STARTS EMPTY ON EVERY LAUNCH. It lives in the task's folder,
	// which outlives a run, and a program reads it from its first line: a second
	// worker of the same task would otherwise be handed the last run's messages
	// as new ones. An inbox that cannot be emptied is not handed over at all, and
	// the program runs as one nobody talks to.
	if w.program.Listens {
		path := filepath.Join(taskDir, delegate.InboxName)
		if os.WriteFile(path, nil, 0o600) == nil {
			sink.inboxPath = path
			childEnv = append(childEnv, delegate.EnvInbox+"="+path)
		}
	}
	brief := strings.TrimSpace(task.Description)
	if brief == "" {
		brief = strings.TrimSpace(task.Title)
	}
	// A PROGRAM WHOSE BRIEF IS WORDS READS NO NOTE ABOVE THEM: it reads its
	// scope off the brief's first line (delegate.Delegate.Words), and the
	// folder it works in is its --dir.
	if note := strings.TrimSpace(w.setup.BriefNote); note != "" && !w.program.Words {
		brief = note + "\n\n" + brief
	}
	started = time.Now()
	sink.record.StartedAt = started
	result, err := delegate.Run(launchCtx, delegate.Launch{
		Name: w.program.Name,
		Bin:  exe,
		Args: delegate.ChildArgs(w.program, w.workspace, brief, delegate.Ceilings{CostUSD: w.cost, Hours: w.elapsed.Hours()},
			delegate.RunFacts{Plain: w.setup.PlainFolder, Crew: w.setup.Crew}),
		// NO PROVIDER KEY IS INHERITED BY THE PROGRAM (delegate.ChildEnv): the API's
		// address and token are what its engine needs; model commands lose both.
		Env:        childEnv,
		Dir:        w.workspace,
		StderrPath: filepath.Join(taskDir, delegateStderrName),
		Grace:      w.setup.Grace,
		Hold:       w.setup.Hold,
		Marker:     launch,
	}, sink)
	// THE INSTANT THE PROCESS WAS GONE, and not the instant its stdout drained
	// ([delegate.Result.ExitedAt] says why; a shell run reads it the same way).
	ended = result.ExitedAt(started, time.Now())
	// THE LIVE STEP GOES THE INSTANT THE PROCESS DOES, before the record, the
	// forwarding or the API's wait for receipts: a price that lands anywhere in
	// that stretch is booked against a program that is gone, and the row must
	// not still read "implement · running" when it is.
	_ = w.store.ClearLive(task.ID)
	// THE RECORD IS WRITTEN AGAIN NOW, WHOLE, AND WHETHER OR NOT A HELLO CAME. A
	// program that died before it said hello is still a program this run
	// started, and its page and its row need its times as much as a finished
	// one's do. A child of ANOTHER BUILD is the one exception: it was never this
	// run's program, and it is not written down as one.
	if sink.mismatch == "" {
		// THE RECEIPTS ARE THIS LAUNCH'S OWN, KEPT IN THE WRITE THAT ENDS IT: the
		// terminal line this process wrote on its own stdout is the one word for
		// which reports it wrote and exactly what they hold
		// (delegate.ReportReceipt). A process that wrote no terminal line, or issued no receipt on it,
		// leaves a record with no receipt, and a report an earlier launch left
		// in the folder is never this launch's.
		sink.record.ReportReceipts = w.program.IssuedReceipts(result.Reading.Terminal)
		sink.record.EndedAt = ended
		// AN EXITED PROGRAM READS NO MORE WORDS, even when a crash or a cut
		// left it no chance to close its inbox itself.
		if sink.record.Listening && sink.record.InboxClosed == "" {
			sink.InboxClosed("it has stopped working")
		}
		_ = delegate.WriteProgram(taskDir, sink.record)
		// THE FORWARDING ENDS BEFORE THE REPORT IS WRITTEN, so the report is
		// read against every note that was ever sent and never lands in an
		// inbox nobody reads.
		sink.endForwarding()
		sink.reportUnheard()
	}
	// The program has exited: its API goes with it, so nothing it left behind
	// can spend, and the calls that were still running write their last turn.
	// THE CLOSE WAITS FOR THE RECEIPTS STILL OWED (modelapi's Server.Close): the
	// call a stop or the ceiling cut in the middle is priced about twenty
	// seconds later, and it has to reach the task's spend rows, the run's total
	// read just below and the conversation's books while all three are open.
	_ = api.Close()

	report := Report{Steps: sink.steps, USD: api.Spent(), TokensIn: int(meter.tokensIn.Load()), TokensOut: int(meter.tokensOut.Load()), TokensCached: int(meter.tokensCached.Load())}
	if sink.lastErr != nil {
		end(sink.steps, "the record failed: "+sink.lastErr.Error(), "")
		return report, sink.lastErr
	}
	if sink.mismatch != "" && ctx.Err() == nil {
		end(sink.steps, sink.mismatch, "")
		return report, errors.New(sink.mismatch)
	}
	if result.Stopped {
		// THE RUN'S OWN ENDING CUT THIS PROGRAM: the context is what ended it, so
		// the error is the context's own and the supervisor records the cut. A
		// terminal the program wrote inside the grace still names the reason.
		reason := "stopped by the run"
		if t := result.Reading.Terminal; t != nil && t.Message != "" {
			reason += ": " + w.program.Name + " said " + t.Message
		}
		end(sink.steps, reason, "")
		return report, err
	}
	// THE CEILING, NOT A CRASH. An estimated reservation can be refused before
	// metered spend reaches the ceiling, so the worker carries the limit as a
	// fact instead of asking the supervisor to infer it from dollars spent.
	if t := result.Reading.Terminal; api.RefusedAtCeiling() > 0 && (t == nil || t.Status != delegate.StatusPass) {
		reason := fmt.Sprintf("%s reached the run's dollar ceiling of $%.2f", w.program.Name, w.cost)
		if t != nil {
			report.Result = delegateResult(w.program, *t)
			if message := strings.TrimSpace(t.Message); message != "" {
				reason += ": " + w.program.Name + " said " + message
			}
		}
		end(sink.steps, reason, report.Result)
		return report, &ProgramEndedError{Status: delegate.StatusBudget, Reason: reason, Result: report.Result, Limit: LimitCost}
	}
	if errors.Is(err, delegate.ErrNoTerminal) {
		reason := fmt.Sprintf("%s exited %d without a terminal record", w.program.Name, result.ExitCode)
		if result.Reading.LastStage != "" {
			reason += "; its last stage was " + result.Reading.LastStage
		}
		end(sink.steps, reason, "")
		return report, errors.New(reason)
	}
	if err != nil {
		end(sink.steps, err.Error(), "")
		return report, err
	}
	t := *result.Reading.Terminal
	report.Result = delegateResult(w.program, t)
	var reason string
	switch t.Status {
	case delegate.StatusPass:
		report.Verdict = t.Verdict()
		end(sink.steps, "finished: "+t.Message, report.Result)
		return report, nil
	case delegate.StatusBudget:
		reason = w.program.Name + " stopped on its own ceiling: " + t.Message
	case delegate.StatusCrashed:
		reason = w.program.Name + " crashed: " + t.Message
	case delegate.StatusFail:
		if t.HandedIn() {
			// A CHANGE THE PROGRAM HANDED IN IS FINISHED, whatever its own check
			// of the project said ([delegate.Terminal.HandedIn]): the run lands
			// it, and the check's word rides on as the verdict, for the
			// conversation to look into rather than to act on.
			report.Verdict = t.Verdict()
			end(sink.steps, "finished: "+t.Message, report.Result)
			return report, nil
		}
		reason = w.program.Name + " did not finish: " + t.Message
	default:
		// `fail`, and any word this build does not know, is work that does not
		// stand: the run reads it as incomplete.
		reason = w.program.Name + " did not finish: " + t.Message
	}
	end(sink.steps, reason, report.Result)
	return report, &ProgramEndedError{Status: t.Status, Reason: reason, Result: report.Result}
}

// ProgramEndedError is a program's own ending when it did not finish: the
// status word its terminal record carried, the sentence the task keeps, and
// its account in full. The run carries it to the session whole
// ([Summary.Program]), which draws the row from the fact rather than from the
// generic "ran and did not finish" — the row that said only that, over an hour
// of work that had submitted a change and said exactly why it would not
// stand, told a person nothing they could act on.
type ProgramEndedError struct {
	// Status is the terminal record's word: fail, budget, crashed, or one
	// this build does not know.
	Status string
	// Reason is the one sentence: `senior-dev did not finish: …`.
	Reason string
	// Result is the program's account: its message, what its model claimed
	// and what it observed ([delegateResult]).
	Result string
	// Limit names a refusal made before actual spend reached the ceiling.
	Limit Limit
}

func (e *ProgramEndedError) Error() string { return e.Reason }

// completerFor is the setup's completer factory in the model API's own
// words, each completer marked so a call keeps the program's own cache
// lineage (session.WithOwnCacheLineage): a program's conversations are its
// own, and the conversation's key stamped over them would put every one of
// them on the conversation's warm instance.
func (w *DelegateWorker) completerFor() func(model string) modelapi.Completer {
	if w.setup.CompleterFor == nil {
		return nil
	}
	return func(model string) modelapi.Completer {
		completer := w.setup.CompleterFor(model)
		if completer == nil {
			return nil
		}
		return ownLineage{completer}
	}
}

// ownLineage is a completer whose calls keep the cache key already on their
// context.
type ownLineage struct{ inner session.Completer }

func (c ownLineage) CompleteWithMessages(ctx context.Context, messages []ai.Message, options ...ai.Option) (*ai.Response, error) {
	return c.inner.CompleteWithMessages(session.WithOwnCacheLineage(ctx), messages, options...)
}

// delegateResult is the ending in words: the deliverable for a program that
// lands text, and for one that lands a tree the program's message with the
// claim and the observation as two sentences, kept apart because the
// program's model and the program itself are two witnesses.
func delegateResult(m delegate.Delegate, t delegate.Terminal) string {
	if !m.LandsTree() {
		if deliverable := t.Deliverable(); deliverable != "" {
			return deliverable
		}
	}
	parts := []string{strings.TrimSpace(t.Message)}
	if claim := t.Claim(); claim != "" {
		parts = append(parts, m.Name+"'s model said: "+claim)
	}
	if observed := t.Observed(); observed != "" {
		parts = append(parts, m.Name+" observed: "+observed)
	}
	if reason := t.Reason(); reason != "" && reason != t.Message {
		parts = append(parts, reason)
	}
	return strings.Join(nonEmpty(parts), ". ")
}

func nonEmpty(parts []string) []string {
	out := parts[:0]
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimRight(strings.TrimSpace(p), "."))
		}
	}
	return out
}

package session

// THE USAGE LEDGER: WHAT THIS MACHINE SPENT, BY DAY, BY MODEL, ON WHAT.
//
// Every figure a spend page wants already existed and none of it was reachable.
// One `journalUsage` line is written per model call (sessionfile.go) and it
// carries the model, the role, the calls, the four token counts, the cost and a
// timestamp — model, cost and time coexisting on exactly one record in the whole
// program. But that record lives INSIDE one conversation's transcript, and the
// replay arm that reads it sums the numbers into a flat [Usage] and throws the
// model, the role and the timestamp away. So "what did opus cost me this month"
// could only be answered by opening every transcript on the machine — the exact
// read `Meta.SpentUSD` was invented to avoid — and "what did I spend on Tuesday"
// could not be answered at all, because a conversation's own spend is a lifetime
// scalar with no day in it.
//
// This is the second write of the same fact, into one machine-wide append-only
// file, keyed by day. It is GLOBAL where a transcript is per-conversation, for
// artifacts.jsonl's reason: "what has this machine been spending on" is a
// cross-project question, and a per-project answer to it is not an answer.
//
// ── SIX RULES ──
//
//   - ONE ROW PER CALL, WRITTEN AS THE CALL IS DECODED. The provider's usage
//     block is in hand at exactly one moment — [Agent.addUsage], the same line
//     that banks the money into the session's own meter — and the row goes out
//     from there. It used to be written at the END OF A TURN instead
//     ([Agent.sealTurn]), which meant a turn that never sealed — interrupted,
//     stopped, crashed, or simply still running while somebody looked — was
//     money the meter had and this file never got. One measured chat held
//     $0.087 of it, every call of a final interrupted turn, invisible to every
//     surface but the status line (issue #269). [Agent.bank] is now the ONE
//     door: nothing can move the meter without offering this file a row, so the
//     two cannot come apart. The turn's seal still stamps the TRANSCRIPT — the
//     duration and the turn's own shape are facts about a turn — and writes
//     nothing here.
//   - IT IS WRITTEN WHERE THE CALL WAS MADE, AND A FOLD IS NOT A CALL. A task
//     node journals its own turns and then its whole tally is folded into the
//     conversation that spawned it (task_run.go's [Agent.foldTaskUsage]), which
//     is right for a session's own books and would be double counting here. The
//     fold has its own door ([Agent.addFoldedUsage]) that writes no ledger line,
//     and this file's totals are therefore each call once. EVERY CHILD AGENT IS
//     UNDER THIS RULE, not only a task node: an adaptive run's worker
//     (orchestrate.go's [orchestrateExec.spend]) journals its own calls here and
//     folds home silently. It folded through the auxiliary door until issue
//     #168, and the day this file's rail reads was double on every one of them.
//   - A FULL QUEUE DOES NOT DISCARD A CHARGE. The turn's goroutine never
//     touches disk and never waits. Overflow is kept for the ledger's one
//     writer. Flush and shutdown include those writes under their existing
//     ceiling. Filesystem failures remain counted by [UsageDrops].
//   - A LINE THAT SPENT NOTHING IS NOT WRITTEN. The emptiness law applied to a
//     file: a call whose usage block or later receipt carries no cost and no
//     tokens leaves no priced row — an explicit unbilled marker records a
//     missing receipt separately, so a day with no line is a day nothing was
//     measured as spent, rather than a day whose rows all say zero.
//   - A CALL THE WIRE NEVER PRICED IS ASKED ABOUT LATE, NEVER GUESSED. A cut
//     stream that named its generation can be matched to the provider's own
//     receipt after the turn has already moved on. A found receipt enters
//     through [Agent.bank] and marks its row reconciled; no id, no route, or no
//     receipt leaves an unbilled marker without invented money and moves
//     [UnbilledCalls] as well. The
//     fetch is background work in internal/provider, so neither the request nor
//     this ledger may make a reply wait.
//   - IT IS READ THROUGH A CACHE THAT READS THE TAIL. Home's clock beats every
//     three seconds and this file grows by a line per call, so a reader that
//     re-parsed the whole file whenever it changed would re-parse it after every
//     turn forever. [UsageCache] keeps what it has parsed and reads only what
//     was appended since ([UsageCache.Read]).
//
// WHAT IT HOLDS AND WHAT IT DOES NOT, said plainly, because a page must not
// imply otherwise. It now holds WHICH SEAT a call ran under — the tier's word
// ([Seat], usage_seat.go), with the registry's own name beside it where the
// call named one ([UsageLine.Role]) — so "did the money go on the seat that
// does the work or the seat that thinks" is answerable from this file alone. It
// still does not hold: the four-way token split (input and output are kept, the
// cache share is not — the journal this line's session id names has it), which
// of the five router slots a call ran under (nothing records that anywhere; the
// seat is the tier's chair and NOT the router's slot), and any title for a task
// or an automation — only their ids, which a page joins against the task index
// and the automations it is already reading.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	procexec "github.com/Agent-Field/codeaf/internal/executor"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/roles"
)

// UsageLedgerName is the file, under the v3 home directory
// (~/.codeaf/v3/usage.jsonl). It is a name beside a path function rather than a
// literal at every call site, for [ArtifactsIndexName]'s reason: two spellings
// of one path are two ledgers with half a person's spending in each.
const UsageLedgerName = "usage.jsonl"

// ChargeID names the paid event independently of its ledger row. Remote events
// retain this identity in old ledgers whose row IDs were unrelated or absent.
//
// It IS [UsageCallID], written out here so the explicit-id path reads the three
// fields in place and copies the row only when it must fingerprint it.
func (line UsageLine) ChargeID() string {
	if id := usageExplicitID(line.CallID, line.RemoteEvent, line.ID); id != "" {
		return id
	}
	return UsageFingerprint(line)
}

// usageDayLayout is the LOCAL calendar day a line belongs to, as an ISO date.
// A day is the unit a person asks about — "what did Tuesday cost" — and it is
// local because their Tuesday is, so a line carries the day it was made in
// beside the instant it was made at, and no reader has to re-derive a calendar
// from a timestamp in some other zone.
const usageDayLayout = "2006-01-02"

// bindUsageLedger fixes an accounting owner's destination before it can spend.
// Tool-only and naming owners bypass newAgent but owe the same lifetime rule.
func (c *Config) bindUsageLedger() {
	c.usageLedger = strings.TrimSpace(c.usageLedger)
	if c.usageLedger == "" {
		c.usageLedger = UsageLedgerPath()
	}
	prepareUsage(c.usageLedger)
}

// UsageLedgerPath resolves the current home's ledger. Accounting owners capture
// it at creation and pass that path to RecordUsage, including after quit.
func UsageLedgerPath() string { return home.Join("v3", UsageLedgerName) }

// UsageLine is one model call or missing-receipt marker in the ledger.
//
// Every field is a fact somebody asked for by name on the spend page, and there
// is nothing here that is not: which day, which model, what for, how many calls,
// how many tokens, how much money, and the three ids that say what the money was
// spent ON — a conversation, a piece of work, an automation.
type UsageLine struct {
	// Kind separates missing-receipt markers from measured calls.
	Kind string `json:"kind,omitempty"`
	// GenerationID links this call to its provider receipt.
	GenerationID string `json:"generation_id,omitempty"`
	// ID names this one row, once, so two readers that meet the same row — a
	// process's own notice of what it just banked and the same row read back
	// off the disk — can count it once. Agent accounting names the row before
	// sharing it with the saved call; RecordUsage names other rows. It is never
	// rewritten: a row already carrying one keeps it. Rows written before this field existed have none, and
	// every reader counts them by position, exactly as it always did.
	ID string `json:"id,omitempty"`
	// SharedID marks modern call identities and bookkeeping rows that cannot
	// cover older saved calls during a take. Absence preserves coverage by
	// historical independent ledger IDs and imported legacy calls.
	SharedID bool `json:"shared_id,omitempty"`
	// Billing is what kind of money this call was — "metered", "included" in a
	// plan — and is written ONLY where the road that answered stated it
	// (internal/provider's billingfact.go): a bound billing door, or the plan
	// overflow a person opted into. Absent means nobody said, which a cap
	// reads as money it may have to stop and a page reads as unknown. It is
	// never inferred from a zero price, a direct key, a label or a sign-in.
	Billing string `json:"billing,omitempty"`
	// Provider is which account road answered — its source id, else its
	// address's host — stamped by the transport per attempt. Absent is
	// nobody said, which is every row before this field.
	Provider string `json:"provider,omitempty"`
	// BillingBasis is the statement Billing came from — `door:<source>/<door>`
	// or `overflow:<door>` — and is present exactly when Billing is.
	BillingBasis string `json:"billing_basis,omitempty"`
	// Price is where USD came from: "provider" for the charge the provider's
	// own usage block carried, "receipt" for its later receipt, "list" for
	// counted tokens times the model's published price. Absent is nobody said,
	// which is every row before this field and every row whose writer did not
	// state it; USD itself keeps its old meaning either way.
	Price string `json:"price,omitempty"`
	// Run is the immutable execution that made this call, when its caller
	// supplied one. Older, auxiliary, or late receipt rows may have no identity;
	// absence must never be read as a single aggregate run.
	Run string `json:"run,omitempty"`
	// CallID follows a paid call through worker, mirrored and reconstructed rows.
	CallID string `json:"call_id,omitempty"`
	// Computer and RemoteEvent identify a mirrored call independently of cursor
	// checkpoints, so a replay cannot charge the same call twice.
	Computer    string `json:"computer,omitempty"`
	RemoteEvent string `json:"remote_event,omitempty"`
	// At is the instant the call was journaled, RFC3339 with nanoseconds.
	At time.Time `json:"at"`
	// Day is At's LOCAL calendar day, "2006-01-02". It is written down rather
	// than derived on read because the reader may be a different process in a
	// different zone, and a day that moves depending on who is asking is not a
	// day (see [usageDayLayout]).
	Day string `json:"day"`
	// Model is what answered, and empty where nobody said. It is the id the
	// provider knows, not a pretty name: a page that wants "opus 4.1" makes that
	// word itself, from one place, the way every other surface does.
	Model string `json:"model,omitempty"`
	// ModelRequested is the id the call went out asking for, written only when
	// it differs from Model. A floating alias such as
	// `~deepseek/deepseek-v4-flash-latest` resolves on the router's side per
	// request, so Model is the concrete id the answer named and this keeps the
	// alias the configuration carried. Absent means the two were the same, or
	// the row predates the field.
	ModelRequested string `json:"model_requested,omitempty"`
	// Role is WHAT the call was for — "title", "guardian", "planner" — on
	// every call that went through the role registry and named itself at the
	// billing door, and empty on the rest, including every call a turn makes
	// for itself. It is internal/roles' vocabulary and NOT the five router
	// slots (execution, conversation, verification, naming, planning): nothing
	// in the program records which slot a call ran under, and a page that
	// labelled this column with those words would be inventing the join.
	Role string `json:"role,omitempty"`
	// LibraryActivity distinguishes recorded learning from explicit answers.
	// Absence on older memory rows preserves that the activity was not recorded.
	LibraryActivity string `json:"library_activity,omitempty"`
	// Seat is WHICH TIER'S MODEL ANSWERED, one word of the closed vocabulary
	// [Seat] spells — reflex, low, worker, high, mastermind, judge, talk — derived at
	// the bank door ([TagUsage], [SeatOfRole], [SeatOfAgent]) and never typed
	// at a call site. It is the fact a spend page wants when it asks whether
	// the money went on the seat that does the work or the seat that thinks,
	// and it rides beside Role: a call the registry seated carries both, and
	// the tier's word stays true of a row whose model id is a fallback, a pin
	// or a rescue, because the seat names the chair the call ran in, not the
	// id that answered.
	//
	// IT IS omitempty LIKE EVERY ADDITIVE FIELD BEFORE IT, and a row without
	// one is a row nobody could seat: every row written before this field
	// existed, an errand that resolved its model outside the registry (a media
	// pin, a document reader, a tool ask), a receipt that arrived late. Empty
	// reads as "nobody said", which is the truth about it.
	Seat Seat `json:"seat,omitempty"`
	// Calls is how many provider requests this line covers, and it is ONE. The
	// field is kept rather than dropped because rows written before issue #269
	// carry a whole turn's worth on one line — an observed `calls: 41` — and a
	// reader summing a year of this file has to be able to add those honestly.
	// Missing-receipt markers carry zero; measured calls carry one.
	Calls int `json:"calls,omitempty"`
	// Input, Output and CacheRead are the tokens.
	Input     int `json:"in,omitempty"`
	Output    int `json:"out,omitempty"`
	CacheRead int `json:"cache_read,omitempty"`
	// USD is what it cost, and zero means nobody could price it rather than that
	// it was free — the same reading [TaskIndexEntry.Cost] has.
	USD float64 `json:"usd,omitempty"`
	// Reconciled marks a row whose figures came from the provider's own receipt
	// after the stream ended without a usage block. It is additive and omitted
	// from every ordinary row and every row written before this field existed.
	Reconciled bool `json:"reconciled,omitempty"`
	// Unbilled marks a missing provider receipt, never a measured zero price.
	Unbilled bool `json:"unbilled,omitempty"`
	// Empty marks a paid request that returned no answer.
	// The role beside it names the reflex, so the row remains useful even to a
	// reader that does not know this build's aggregate counters.
	Empty bool `json:"empty,omitempty"`
	// Session is the id of the conversation the call was made in. For a
	// piece of work it is the NODE's own journal id and not the conversation
	// that asked for it, which is why Task sits beside it: the pair is what
	// identifies where the money went.
	Session string `json:"session,omitempty"`
	// Task is the id of the node this call was made inside, and empty in a
	// conversation. It is the node's id within its session, exactly as
	// [TaskIndexEntry.ID] is, so the two join.
	Task string `json:"task,omitempty"`
	// Root is the CONVERSATION the work this call was made inside belongs to,
	// and it is empty on a conversation's own line — where Session already names
	// it — and on an automation's run, which its automation owns.
	//
	// IT IS THE ONE FIELD THAT MAKES A FAMILY ADDABLE. Session on a node's line
	// is the NODE's journal, which is a file nobody outside the family has heard
	// of, and Task is a small integer that restarts with every conversation; so
	// with those two alone, "what has this conversation's work cost so far"
	// could not be asked of this file at all — it could only be waited for,
	// until each node closed and its tally was folded into the conversation's
	// own books ([Agent.foldTaskUsage]). It is written on every agent inside a
	// family, at every depth and on the check and repair rounds as well, so a
	// reader that sums it gets the whole subtree.
	//
	// A FOLD STILL WRITES NO LINE, so a closed node's calls are counted here
	// exactly once — under the node that made them — and never again under the
	// conversation they were folded into.
	//
	// It is ADDITIVE, and absence is ordinary: every line written before this
	// field existed decodes without it, which reads as "this is not a family's
	// line", and every one of them is a conversation's or a standing item's.
	Root string `json:"root,omitempty"`
	// Standing is the id of the standing item whose firing made the call, on a
	// line an older build wrote. Nothing writes it now; it is read so the money
	// those firings spent still belongs to a promise ([UsageBySubject] reads it
	// as an automation).
	Standing string `json:"standing,omitempty"`
	// Automation is the automation whose run or watch made the call
	// (automation_run.go), and empty on every other line. A run is InTask and
	// may also carry a Task id; [UsageBySubject] prefers this one, because a
	// person recognises the automation they saved long before they recognise
	// the run it spawned.
	Automation string `json:"automation,omitempty"`
	// Workspace is the project root the call was made against — what a page
	// groups by, and empty for a conversation held nowhere in particular.
	Workspace string `json:"workspace,omitempty"`
	// FactoryJob is the factory job this call was spent for, as
	// `owner/name#number` ([JobLedgerName]), on every row of a job's family:
	// its steps, its own chat and their children. It is what lets the factory
	// say which models its jobs used without opening a transcript, and it is
	// empty on every other row and on every row written before it existed.
	FactoryJob string `json:"factory_job,omitempty"`

	// ── what the lane that served it did (docs/ARCHITECTURE.md, Decision 10)
	//
	// A model id is an address and the LANE is the machine behind it. One id is
	// served by a dozen endpoints that differ by 7× on the wait before the
	// first token and by 12× on how fast they write, at roughly the same price,
	// so a spending row that names only the model cannot answer the question a
	// person asks after a slow afternoon: was it the model, or was it the
	// machine we happened to be routed to. These five fields are that answer,
	// and they are the only ones in this struct that describe HOW rather than
	// HOW MUCH.
	//
	// EVERY ONE OF THEM IS omitempty AND EVERY ZERO MEANS "NOBODY SAID". A call
	// to an endpoint that is not a router names no lane; a call that was not
	// timed has no first-token figure; a call that was never hedged has no
	// waste. The emptiness law is the whole reason they can be added to a file
	// that already has a year of rows in it: an old row decodes with all five
	// absent, which reads as "not known", which is the truth about it.

	// Lane is the machine that answered, spelled exactly as the router spelled
	// it — the `provider` field of a streamed chunk. It is the vendor's own
	// name and it arrived from the wire; nothing in this build holds a list of
	// them.
	Lane string `json:"lane,omitempty"`
	// TTFTms is the wait before the first token, in milliseconds. It is the
	// half of a call's duration a person actually feels: the rest of the answer
	// arrives while they are reading.
	TTFTms int64 `json:"ttft_ms,omitempty"`
	// TPS is output tokens per second over the generation window — the first
	// token to the last, and NOT the whole call, because dividing an answer by
	// a duration that begins with a queue is how a warm lane behind a long
	// prompt gets recorded as a slow one.
	TPS float64 `json:"tps,omitempty"`
	// Hedged marks a call that was rescued: it went slow, a second request went
	// to another lane, and one of the two came back first. It is on the row
	// because a hedge is the one thing in this build that can spend money
	// twice, and a bill that cannot be told apart from an ordinary one is a
	// mechanism nobody can audit.
	Hedged bool `json:"hedged,omitempty"`
	// HedgeWasteUSD is what the LOSING half of that pair cost. Cancelling a
	// stream stops the billing on most lanes and on some it does not, so this
	// is zero on a clean rescue and a real figure on a lane that charged for
	// the tokens it had already written. It is the number the hedge budget is
	// judged on: the mechanism is worth having exactly while this stays small
	// beside the seconds it bought.
	HedgeWasteUSD float64 `json:"hedge_waste_usd,omitempty"`
}

// usageFromResponse folds what a finished call taught us about its lane onto
// the line that records what it cost.
//
// IT TAKES PLAIN VALUES AND NOT A PROVIDER TYPE, deliberately. This file is the
// engine's ledger and the transport is `internal/provider`; a struct passed
// between them would be a third place that has to agree about units, and the
// units are exactly where this has gone wrong before (a per-token price read as
// a per-million one). So: ttft and gen are durations, output is a token count,
// and the only arithmetic here is the one derivation — tokens per second over
// the generation window — which lives here so that two callers cannot compute
// it two ways.
//
// THE EMPTINESS LAW IS ENFORCED HERE RATHER THAN TRUSTED. A zero duration
// writes no first-token figure, an answer too short or too quick to rate writes
// no rate, and a hedge that wasted nothing writes no waste. That is what keeps
// an ordinary row exactly as wide as it was before lanes existed, and it is why
// a reader may take any figure that IS on a row as something somebody measured.
func usageFromResponse(line UsageLine, lane string, ttft, gen time.Duration, output int, hedged bool, hedgeWaste float64) UsageLine {
	line.Lane = strings.TrimSpace(lane)
	if ttft > 0 {
		line.TTFTms = ttft.Milliseconds()
	}
	if output > 0 && gen > 0 {
		line.TPS = float64(output) / gen.Seconds()
	}
	line.Hedged = hedged
	if hedgeWaste > 0 {
		line.HedgeWasteUSD = hedgeWaste
	}
	return line
}

// ── WHAT ONE AGENT'S OWN CALL WAS SERVED BY ─────────────────────────────────
//
// The five fields above are known at two different moments and the row is
// written at the second. The first-token wait is known while the answer is
// still arriving, spread across chunks that reach the loop one at a time; the
// lane and the hedge are known when the answer lands, and the row goes out in
// that same breath ([Agent.addUsage]). So something has to hold what was seen
// ACROSS THE STREAM until the answer closes it, and that is the whole of what a
// witness is.
//
// IT BELONGS TO ONE AGENT AND IS FILLED ONLY BY THAT AGENT'S OWN REQUESTS.
// `internal/provider` folds every finished stream into a ledger keyed by MODEL
// and shared by every agent in this process ([provider.LastServed]), so reading
// a first-token wait back out of THAT would credit one conversation's lane to
// another conversation's row the moment two of them work at once — the invented
// measurement docs/ARCHITECTURE.md Decision 10 forbids. A witness cannot make
// that mistake, because nothing but this agent's own stream ever writes to it.
//
// AND IT HOLDS THE MOST RECENT ANSWER AND NOTHING ELSE, exactly as
// [provider.ServedEndpoint] does and for its reason. A turn is many requests
// and one row, so all five figures describe the SAME request — the last one —
// rather than a lane from one, a wait from another and a rate from a third.

// laneFacts is what a finished request taught us about the machine that served
// it, in the plain values [usageFromResponse] writes a row from. It is plain
// values and not a provider type for that function's own stated reason: the
// units are where this has gone wrong before, and a struct shared with the
// transport would be a third place that has to agree about them.
type laneFacts struct {
	Lane   string
	TTFT   time.Duration
	Gen    time.Duration
	Output int
	Hedged bool
	Waste  float64
}

// hedgeSeen is one call's [provider.HedgeReport] read into plain values, so
// that everything below this line is drivable without a transport.
type hedgeSeen struct {
	lane   string
	hedged bool
	waste  float64
	// fault says the watch judged the failure to be the PATH rather than the
	// machine, which is the one verdict that must not reach a lane's row as
	// timing.
	fault bool
}

// readHedge reads one call's hedge report, and answers correctly for the nil
// report every call in a build with no watch behind it has.
//
// THE LANE IS THE WINNER WHEN THERE WAS A RACE AND THE SERVED ENDPOINT
// OTHERWISE. The report names a winner only on a call that actually hedged
// (internal/provider's hedgeRace.settle writes the pair under that condition
// alone), and on every ordinary call the endpoint slot the turn already stamps
// is the same fact read off the same chunk. So one of the two always names the
// machine that answered and neither of them is a guess.
func readHedge(report *provider.HedgeReport, served string) hedgeSeen {
	seen := hedgeSeen{
		lane:   strings.TrimSpace(served),
		hedged: report.Hedged(),
		waste:  report.Waste(),
		fault:  report.PathFault(),
	}
	if winner, _ := report.Lanes(); strings.TrimSpace(winner) != "" {
		seen.lane = strings.TrimSpace(winner)
	}
	return seen
}

// responseOutput is how many tokens an answer wrote, and nothing at all where
// the provider counted none — a cut stream, a refused call, an answer that came
// back with no usage frame behind it. It is the denominator of the rate, so a
// guess here would be a figure on the row that nobody measured.
func responseOutput(response *ai.Response) int {
	if response == nil || response.Usage == nil {
		return 0
	}
	return response.Usage.CompletionTokens
}

// laneWitness is one agent's account of how its own last request was served.
type laneWitness struct {
	// mu is the witness's own, and it is deliberately not the agent's: this is
	// written from the stream goroutine while the turn holds a.mu for its own
	// state transitions, and a measurement is never worth a lock ordering.
	mu sync.Mutex
	// began is when the request went out; first and last are the arrival of the
	// first and the latest chunk of the answer to it. They are the session's OWN
	// clock on its OWN stream, which is the only clock in this program that can
	// time one agent's call without borrowing another agent's.
	//
	// NOTHING IS HELD BEYOND THEM. The witness used to keep the finished row
	// until the turn's seal came for it, because the seal was where the ledger
	// was written; the row is now written on the call itself
	// ([laneWitness.answered] hands it straight to [Agent.addUsage]), so there is
	// no measurement waiting here for a later writer to mis-file.
	began time.Time
	first time.Time
	last  time.Time
}

// reset forgets the turn before. A turn is the scope a measurement is true in,
// so a fresh one starts knowing nothing rather than knowing what the last one
// happened to be served by.
func (w *laneWitness) reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.began, w.first, w.last = time.Time{}, time.Time{}, time.Time{}
}

// sent starts the first-token clock, and it is called where the request
// actually goes out and nowhere else: a clock started any earlier would time
// this package's own preparation and write it down as the lane's wait.
func (w *laneWitness) sent(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.began, w.first, w.last = now, time.Time{}, time.Time{}
}

// token records one chunk arriving. The first closes the first-token wait and
// every one after it extends the generation window — the two are separated
// here for [UsageLine.TPS]'s stated reason: a rate over a window that begins
// with a queue records a warm lane behind a long prompt as a slow one.
func (w *laneWitness) token(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.began.IsZero() {
		return
	}
	if w.first.IsZero() {
		w.first = now
	}
	w.last = now
}

// answered folds one finished request's lane and hedge onto what was timed.
//
// A PATH FAULT IS NOT A LANE'S FAULT. Where the watch judged the failure to be
// the path rather than the machine, the seconds are a fact about somebody's
// network and there is no fact about the endpoint in them at all — so the
// timing is dropped here exactly as internal/provider's [streamWatch.sighting]
// refuses to fold it into a belief. What the call spent and whether it hedged
// are still true and stay.
// IT HANDS THE ROW BACK AND KEEPS NOTHING, which is what makes a measurement
// belong to exactly one call. Both readers want it in the same breath: the
// ledger row this call is about ([Agent.addUsage]) and the status line, which
// has to hear who answered now — an answer whose lane arrives a minute later is
// a fact about a turn nobody is looking at any more.
func (w *laneWitness) answered(seen hedgeSeen, output int) laneFacts {
	w.mu.Lock()
	defer w.mu.Unlock()
	row := laneFacts{Lane: seen.lane, Hedged: seen.hedged, Waste: seen.waste}
	if !seen.fault && !w.began.IsZero() && !w.first.IsZero() {
		row.TTFT = w.first.Sub(w.began)
		row.Gen = w.last.Sub(w.first)
		row.Output = output
	}
	w.began, w.first, w.last = time.Time{}, time.Time{}, time.Time{}
	return row
}

// ── the writer ──────────────────────────────────────────────────────────────
//
// One goroutine per ledger path, holding one descriptor, draining one bounded
// queue. It is internal/history's shape and it is here for internal/history's
// reason — "capture must never block the input path" — with one difference that
// matters: history batches on a ticker because a person can type faster than a
// disk. This writer wakes on the row itself, batches only rows already queued,
// and flushes immediately when the queue is quiet.

// usageQueueDepth bounds the ordinary background queue. Overflow writes through
// independently rather than dropping a charge.
const usageQueueDepth = 256

// usageFlushLimit is the longest [FlushUsage] may wait for the rows in front of
// it, across every ledger it is flushing. The first write scans the ledger's
// identities, so even a working mount can need time for a large ledger. The
// two-second ceiling keeps a stalled mount from holding the terminal open.
// It is a var only so a test can shrink it: a test that wants the
// deadline to fire should say so in one line rather than put load on the box to
// provoke it.
var usageFlushLimit = 2 * time.Second

// usageWrite is one thing a writer is asked to do: append a row, or — where the
// row is nil — close `done` once everything queued before it has been written.
// The flush travels through the SAME queue as the rows, which is what makes it
// an answer about them rather than a race with them.
type usageWrite struct {
	row       *UsageLine
	journaled bool
	id        string
	line      []byte
	done      chan struct{}
}

// usageWriter is one ledger file's background writer.
type usageWriter struct {
	queue        chan usageWrite
	stopped      chan struct{}
	journalWake  chan struct{}
	journalStop  chan struct{}
	journalDone  chan struct{}
	path         string
	beforeWrite  func()
	admitted     atomic.Int64 // rows taken in, in writing order
	handled      atomic.Int64 // rows written or dropped
	overflowMu   sync.Mutex
	overflow     map[chan struct{}]struct{}
	overflowRows []usageWrite
	missed       int64 // pending rows already in usageDropped, under overflowMu

	// retrySleep waits out one backoff between a failed write and its retry. It
	// is nil everywhere but a test, where nil means [time.Sleep]: a test that
	// repairs a disk and then waits for the retry would otherwise be racing a
	// real timer of up to [usageRetryCap] against a real ceiling, and which of
	// them wins would depend on how busy the machine is. It is read on the
	// writer's goroutine only after a row has been handed over, so a test sets
	// it before recording, the way it sets beforeWrite.
	retrySleep func(time.Duration)
}

// usageDropped counts serialization and filesystem failures across all ledgers,
// and rows still pending when a wait reached [usageFlushLimit]; a pending row
// that is written later takes its count back ([usageWriter.noteMiss]).
// A full queue no longer contributes: overflow writes through instead.
var usageDropped atomic.Int64

// unbilledCalls is process-wide for the same reason [usageDropped] is: every
// reader asks whether the machine's figures are short, not which conversation
// first learned that one call could not be priced.
var unbilledCalls atomic.Int64

// UsageDrops is how many spending records this process failed to write down.
// Zero is the ordinary answer and a surface says nothing about it; anything
// else means every total taken off a ledger is short by that many calls.
func UsageDrops() int64 { return usageDropped.Load() }

// UnbilledCalls is how many calls this process knows the provider charged for
// and could not put a figure on. Zero is the ordinary answer and is rendered as
// nothing; a nonzero answer says every ledger total may be short by those calls.
func UnbilledCalls() int64 { return unbilledCalls.Load() }

// dropUsageRow counts one row that never reached a file.
func dropUsageRow() { usageDropped.Add(1) }

// countUnbilledCall records one charged call for which no receipt could be had.
func countUnbilledCall() { unbilledCalls.Add(1) }

// CountUnbilledCall lets a provider consumer outside a session agent report
// the same missing price. The resident leaf path is such a consumer: it has a
// node banker but no [Agent] method to receive the reconciliation.
func CountUnbilledCall() { countUnbilledCall() }

// usageWritersMu guards only admission, never journal I/O or projection.
//
// A writer, once started, lives as long as the process. There is one path in an
// ordinary run and a handful in a test binary, so the map is bounded in practice
// by how many ledgers a process is asked to write rather than by anything this
// file has to enforce.
var (
	usageWritersMu sync.Mutex
	usageWriters   = map[string]*usageWriter{}
)

// usageWriterFor answers the writer for a path, starting it on the first row.
func usageWriterFor(path string) *usageWriter {
	usageWritersMu.Lock()
	defer usageWritersMu.Unlock()
	return usageWriterForLocked(path)
}

func usageWriterForLocked(path string) *usageWriter {
	if writer := usageWriters[path]; writer != nil {
		return writer
	}
	writer := &usageWriter{
		path:        path,
		queue:       make(chan usageWrite, usageQueueDepth),
		stopped:     make(chan struct{}),
		journalWake: make(chan struct{}, 1),
		journalStop: make(chan struct{}),
		journalDone: make(chan struct{}),
		overflow:    make(map[chan struct{}]struct{}),
	}
	usageWriters[path] = writer
	go writer.journalLoop(path)
	go writer.run(path)
	return writer
}

// The journal inherits the shared writer's lifetime and clock context, rather
// than the recording caller's. Its separate loop can sync while projection stalls.
func (w *usageWriter) journalLoop(path string) {
	defer close(w.journalDone)
	pending := pendingUsage(path)
	for {
		select {
		case <-w.journalWake:
			pending.startSync(path)
		case <-w.journalStop:
			pending.startSync(path)
			pending.finishSync()
			return
		}
	}
}

func (w *usageWriter) wakeJournal() {
	select {
	case w.journalWake <- struct{}{}:
	default:
	}
}

// pendingOverflow captures the writes already admitted without waiting under a
// lock. Later writes belong to a later flush; shutdown admits no later writes.
func (w *usageWriter) pendingOverflow() []chan struct{} {
	w.overflowMu.Lock()
	defer w.overflowMu.Unlock()
	pending := make([]chan struct{}, 0, len(w.overflow))
	for done := range w.overflow {
		pending = append(pending, done)
	}
	return pending
}

// waitOutRetry sleeps one backoff before a failed write is tried again, through
// the seam a test may have put in [usageWriter.retrySleep].
func (w *usageWriter) waitOutRetry(delay time.Duration) {
	if w.retrySleep != nil {
		w.retrySleep(delay)
		return
	}
	time.Sleep(delay)
}

// run projects journaled rows in order. Failed rows stay in memory with capped
// backoff; close can reach its deadline while the journal keeps the durable copy.
func (w *usageWriter) run(path string) {
	defer close(w.stopped)
	defer func() {
		close(w.journalStop)
		<-w.journalDone
		RecoverUsage(path)
	}()
	var identities usageIdentityCursor
	write := func(rows []usageWrite) {
		charges := 0
		for _, row := range rows {
			if row.line != nil || row.row != nil {
				charges++
			}
		}
		if charges == 0 {
			return
		}
		if w.beforeWrite != nil {
			w.beforeWrite()
		}
		delay := time.Duration(0)
		for {
			var err error
			for i := range rows {
				row := &rows[i]
				if row.row != nil && row.line == nil {
					var payload []byte
					payload, err = json.Marshal(*row.row)
					if err == nil {
						row.line = append(payload, '\n')
					}
				}
				if err == nil && len(row.line) > usageLineBytes {
					err = errors.New("usage row exceeds reader limit")
				}
				if err == nil && row.line != nil && !row.journaled {
					var needsSync bool
					needsSync, err = pendingUsage(path).append(path, *row)
					if err == nil {
						row.journaled = true
						if needsSync {
							w.wakeJournal()
						}
					}
				}
				if err != nil {
					break
				}
			}
			written := 0
			if err == nil {
				file := openUsageLedger(path)
				if file == nil {
					err = errors.New("open usage ledger")
				} else {
					written, err = identities.append(file, rows)
					// The pending journal owns background durability. Sync the ledger
					// before compaction, rather than stalling every projection batch.
					file.Close()
				}
			}
			if err == nil {
				w.rowsHandled(int64(charges))
				for range written {
					announceUsageWritten()
				}
				return
			}
			identities = usageIdentityCursor{}
			for _, row := range rows {
				if row.line != nil || row.row != nil {
					pendingUsage(path).failed(row.id)
				}
			}
			delay = nextUsageRetryDelay(delay)
			w.waitOutRetry(delay)
		}
	}
	batch := make([]usageWrite, 0, usageWriteBatchSize)
	flush := func() {
		write(batch)
		clear(batch)
		batch = batch[:0]
	}
	for work := range w.queue {
		if work.done != nil {
			if len(batch) > 0 {
				flush()
			}
			w.writeOverflow(write)
			close(work.done)
			continue
		}
		if work.line != nil || work.row != nil {
			batch = append(batch, work)
			if len(batch) == usageWriteBatchSize || len(w.queue) == 0 {
				flush()
			}
		}
		if len(w.queue) == 0 {
			w.writeOverflow(write)
		}
	}
	if len(batch) > 0 {
		flush()
	}
	w.writeOverflow(write)
}

// usageWatchers are told after a row reaches the file. Spending happens outside
// chat turns (Factory triage, scouts, page AI), so a reader of today's figure
// can't wait for a turn's ending to know the ledger moved.
var usageWatchers struct {
	sync.Mutex
	next int
	of   map[int]func()
}

// OnUsageWritten calls watch after each row reaches the ledger, on the writer's
// goroutine, so watch must not block. The answer stops the watching.
func OnUsageWritten(watch func()) (stop func()) {
	usageWatchers.Lock()
	defer usageWatchers.Unlock()
	if usageWatchers.of == nil {
		usageWatchers.of = map[int]func(){}
	}
	id := usageWatchers.next
	usageWatchers.next++
	usageWatchers.of[id] = watch
	return func() {
		usageWatchers.Lock()
		defer usageWatchers.Unlock()
		delete(usageWatchers.of, id)
	}
}

func announceUsageWritten() {
	usageWatchers.Lock()
	defer usageWatchers.Unlock()
	for _, watch := range usageWatchers.of {
		watch()
	}
}

// openUsageLedger opens the current generation; a failed open leaves rows pending.
func openUsageLedger(path string, mode ...int) *os.File {
	if directory := filepath.Dir(path); directory != "" && directory != "." {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil
		}
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if len(mode) != 0 {
		flags = mode[0] | os.O_APPEND
	}
	file, err := fsreplace.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil
	}
	return file
}

// FlushUsage waits until every row handed to [RecordUsage] before this call has
// reached the disk. It is the seam a process on its way out uses
// ([v3Process.closeAll] calls it after the conversations have closed, so the
// last turn's spending is on disk before the terminal comes back), and the one
// a test uses instead of sleeping — internal/history's Close is the same door
// for the same reason.
//
// IT WAITS FOR THE WRITES, deliberately: a caller asking for
// a flush is asking to be told when the writing is done, and a flush that gave
// up early would be an answer about nothing. Nothing on a turn path may call it.
//
// IT ANSWERS WHICH OF THE TWO THINGS HAPPENED, true when everything in front of
// it reached the disk and false when the ceiling fired first. Returning either
// way is deliberate and stays; what was missing is the one bit the caller cannot
// work out for itself, and a caller that reads the return as a JOIN when it was
// a deadline goes on to do something the rows are still in the way of. A test
// that treats it as a join and then lets its temp directory be removed is
// exactly that: the writer's next append rebuilds the directory underneath the
// cleanup. A caller that wants a join wants [StopUsageWriter] or [CloseUsage].
func FlushUsage() bool {
	return flushUsage("")
}

// flushUsage drains one path without stopping its shared writer. An empty path
// selects every writer for [FlushUsage]. Rows admitted later may keep writing.
func flushUsage(path string) bool {
	marks := usageJournalMarks(path)
	until := time.Now().Add(usageFlushLimit)
	dones := enqueueUsageFlush(path)
	// IT WAITS UNDER A CEILING, because the one thing it waits on is the thing
	// this whole file exists to survive. A writer parked inside [openUsageLedger]
	// on a stalled mount never drains its queue again, so an unbounded flush
	// never returns, and the caller that pays for it is [v3Process.closeAll],
	// which means a hung ~/.codeaf stopped the terminal from coming back. The
	// turn path was kept off the disk and the exit path was handed to it instead.
	// The bargain settles it: a spending record is worth less than the turn that
	// earned it, and less than the exit as well. One deadline covers the whole
	// call rather than each writer, so N stalled ledgers cost what one does.
	deadline := time.NewTimer(usageFlushLimit)
	defer deadline.Stop()
	for _, done := range dones {
		select {
		case <-done:
		case <-deadline.C:
			for _, writer := range usageWritersAt(path) {
				writer.noteMiss()
			}
			return false
		}
	}
	return awaitUsageJournals(marks, until)
}

// usageJournalMarks is, for path's journal (every journal when path is empty),
// how many rows had been journaled when a flush or drain began.
func usageJournalMarks(path string) map[*usagePending]uint64 {
	marks := map[*usagePending]uint64{}
	usagePendingPaths.Range(func(key, value any) bool {
		if path == "" || key.(string) == path {
			pending := value.(*usagePending)
			marks[pending] = pending.appendedSoFar()
		}
		return true
	})
	return marks
}

// awaitUsageJournals waits, until deadline, for each journal to have synced the
// rows it held when its mark was taken.
//
// A SETTLE IS NOT DONE UNTIL THE JOURNAL SYNC IS. A sync locks the ledger, and
// locking it creates the ledger's folder and file if they are gone; a sync still
// pending after a close used to land in a home its owner had already removed (a
// test's TempDir cleanup: "directory not empty"). So whoever waits for rows to
// be written also waits for them to be durable, under the same ceiling, and
// nothing of theirs writes into the home after the wait answers.
func awaitUsageJournals(marks map[*usagePending]uint64, deadline time.Time) bool {
	for pending, mark := range marks {
		for !pending.syncedThrough(mark) {
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(usageDrainPoll)
		}
	}
	return true
}

// usageDrainPoll is how often [drainUsage] looks at its writer's count.
const usageDrainPoll = time.Millisecond

// drainUsage waits, under [usageFlushLimit], for the rows path's writer has taken
// in so far. It leaves the writer running, so other conversations keep recording.
//
// IT READS A COUNT AND HANDS THE WRITER NOTHING. A flush marker carries a channel
// the writer closes, and the writer outlives whoever asks: a channel made inside
// a test's synctest bubble and closed from outside it kills the test process.
// Rows are handled in the order taken in, so the count covers these rows exactly,
// and later traffic can't hold the wait open.
func drainUsage(path string) bool {
	writers := usageWritersAt(path)
	if len(writers) == 0 {
		return true
	}
	writer := writers[0]
	marks := usageJournalMarks(path)
	target := writer.admitted.Load()
	deadline := time.Now().Add(usageFlushLimit)
	for writer.handled.Load() < target {
		if time.Now().After(deadline) {
			writer.noteMiss()
			return false
		}
		time.Sleep(usageDrainPoll)
	}
	// A journal still syncing is no projection miss, so it is not counted as one.
	return awaitUsageJournals(marks, deadline)
}

// usageWritersAt answers the writer at path, or every writer for an empty path.
func usageWritersAt(path string) []*usageWriter {
	usageWritersMu.Lock()
	defer usageWritersMu.Unlock()
	writers := make([]*usageWriter, 0, len(usageWriters))
	for ledger, writer := range usageWriters {
		if path == "" || ledger == path {
			writers = append(writers, writer)
		}
	}
	return writers
}

// noteMiss leaves a trace of a wait that reached its ceiling with rows still
// pending. Those rows are written if the process lives and lost if it exits, so
// they count as short until written, once however many waits reach the ceiling.
func (w *usageWriter) noteMiss() {
	pending := w.admitted.Load() - w.handled.Load()
	if pending <= 0 {
		return
	}
	w.overflowMu.Lock()
	if extra := pending - w.missed; extra > 0 {
		w.missed += extra
		usageDropped.Add(extra)
	}
	w.overflowMu.Unlock()
	log.Printf("usage: %d rows pending for %s after %s", pending, w.path, usageFlushLimit)
}

// rowsHandled ends n rows' wait, written or dropped, and takes back the count
// of any that [usageWriter.noteMiss] had called short.
func (w *usageWriter) rowsHandled(n int64) {
	w.handled.Add(n)
	w.overflowMu.Lock()
	back := min(w.missed, n)
	w.missed -= back
	w.overflowMu.Unlock()
	usageDropped.Add(-back)
}

// StopUsageWriter ends ONE path's writer and waits for it, the same detach and
// join [CloseUsage] performs for every writer at once, for a caller that is
// finished with one ledger while the process goes on. A test that made its
// ledger a stalled path is the caller that needs it: its directory is about to
// be removed, and a writer still holding rows for that path would rebuild it.
//
// It answers true when the writer is really finished. False is the same bargain
// the rest of this file states: a writer parked inside [openUsageLedger] on a
// path that never answers is left behind rather than held onto, because a
// spending record is worth less than the exit.
func StopUsageWriter(path string) bool {
	writer := detachUsageWriter(path)
	if writer == nil {
		return true
	}
	deadline := time.NewTimer(usageFlushLimit)
	defer deadline.Stop()
	select {
	case <-writer.stopped:
		return true
	case <-deadline.C:
		return false
	}
}

// detachUsageWriter removes one path's writer from the registry and closes its
// queue UNDER the writers lock, [detachUsageWriters]' rule for the same reason:
// a concurrent [RecordUsage] or [enqueueUsageFlush] must never send on a queue
// that is closing.
func detachUsageWriter(path string) *usageWriter {
	usageWritersMu.Lock()
	defer usageWritersMu.Unlock()
	writer := usageWriters[path]
	if writer == nil {
		return nil
	}
	delete(usageWriters, path)
	close(writer.queue)
	return writer
}

// enqueueUsageFlush hands a flush marker to the selected writers UNDER the writers
// lock, the same door [RecordUsage] enqueues through, so a marker is never sent
// on a queue [CloseUsage] closed under that lock (a send on a closed channel
// would panic the process). The send is non-blocking for [RecordUsage]'s
// reason: a full queue is a writer stalled on a disk that is not answering, and
// a flush will not wait on a marker that cannot land, no more than on a row that
// cannot. An unaccepted marker makes the bounded flush report false.
func enqueueUsageFlush(path string) []chan struct{} {
	usageWritersMu.Lock()
	defer usageWritersMu.Unlock()
	dones := make([]chan struct{}, 0, len(usageWriters))
	for ledger, writer := range usageWriters {
		if path != "" && ledger != path {
			continue
		}
		dones = append(dones, writer.pendingOverflow()...)
		done := make(chan struct{})
		if writer.keepingRows() {
			writer.addBarrier(done)
			dones = append(dones, done)
			continue
		}
		select {
		case writer.queue <- usageWrite{done: done}:
		default:
			// The queue is full, so its writer will reach the kept rows, and
			// it takes them only once everything queued has been written.
			writer.addBarrier(done)
		}
		dones = append(dones, done)
	}
	return dones
}

// CloseUsage stops every writer the process registry started and waits, under
// one ceiling, until each run loop has returned. Closing and detaching happen
// under the same lock as row enqueue, so no sender can retain a queue after its
// owner closes it.
func CloseUsage() {
	writers := detachUsageWriters()
	// ONE DEADLINE COVERS THE WHOLE CALL, for [FlushUsage]'s reason: a writer
	// parked inside [openUsageLedger] on a stalled mount never returns from its
	// run loop, so an unbounded wait here would be a hung ~/.codeaf holding the
	// exit open. The bargain holds, a writer still stuck when the ceiling fires
	// is left behind at that cost, the same one [FlushUsage] already accepts.
	deadline := time.NewTimer(usageFlushLimit)
	defer deadline.Stop()
	for _, writer := range writers {
		select {
		case <-writer.stopped:
		case <-deadline.C:
			for _, left := range writers {
				left.noteMiss()
			}
			return
		}
	}
}

// detachUsageWriters removes every writer from the registry and closes its
// queue UNDER the writers lock, so the run loop ends by ranging to completion
// and a concurrent enqueue ([RecordUsage] or [enqueueUsageFlush]) can never
// send on the closed queue.
func detachUsageWriters() []*usageWriter {
	usageWritersMu.Lock()
	defer usageWritersMu.Unlock()
	writers := make([]*usageWriter, 0, len(usageWriters))
	for path, writer := range usageWriters {
		writers = append(writers, writer)
		delete(usageWriters, path)
		close(writer.queue)
	}
	return writers
}

// RecordUsage writes a complete row to its journal before queueing ledger
// projection. Disk errors are logged and retried without failing the caller's chat.
// Calls with no money or tokens do not create ledger rows.
func RecordUsage(path string, line UsageLine) {
	// Every live producer is modern, even when it has no saved-call identity.
	// Only imported historical calls may cover the old ordered prefix.
	line.SharedID = true
	queueUsage(path, line)
}

// RecordImportedUsage restores a saved call, preserving the ordered-prefix
// coverage of historical calls that have no shared identity.
func RecordImportedUsage(path string, line UsageLine) {
	queueUsage(path, line)
}

func queueUsage(path string, line UsageLine) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if !line.Unbilled && line.Input == 0 && line.Output == 0 && line.USD == 0 {
		return
	}
	if line.At.IsZero() {
		line.At = time.Now()
	}
	if strings.TrimSpace(line.Day) == "" {
		line.Day = line.At.Local().Format(usageDayLayout)
	}
	// Agent accounting shares an identity with its saved call before enqueueing.
	// Other callers get a fresh row identity here ([UsageLine.ID]).
	if id := strings.TrimSpace(line.CallID); id != "" && strings.TrimSpace(line.ID) == "" {
		line.ID = id
	}
	if strings.TrimSpace(line.ID) == "" {
		line.ID = newUsageRowID()
	} else {
		line.SharedID = true
	}
	if strings.TrimSpace(line.RemoteEvent) != "" {
		line.SharedID = true
	}
	prepareUsage(path)
	payload, err := json.Marshal(line)
	work := usageWrite{id: line.ChargeID(), row: &line}
	needsSync := false
	if err == nil {
		work.line = append(payload, '\n')
		if len(work.line) <= usageLineBytes {
			needsSync, err = pendingUsage(path).append(path, work)
		} else {
			err = errors.New("usage row exceeds reader limit")
		}
	}
	if err == nil {
		work.journaled = true
	} else {
		pendingUsage(path).failed(work.id)
	}
	usageWritersMu.Lock()
	writer := usageWriterForLocked(path)

	writer.admitted.Add(1)
	if needsSync {
		writer.wakeJournal()
	}
	// While rows are kept, new ones join them: the queue can then only shrink,
	// so steady traffic can't hold the kept rows back.
	if !writer.keepingRows() {
		select {
		case writer.queue <- work:
			usageWritersMu.Unlock()
			return
		default:
		}
	}
	writer.addOverflow(work)
	usageWritersMu.Unlock()
}

// keepingRows says the writer still holds kept rows. Callers hold usageWritersMu.
func (w *usageWriter) keepingRows() bool {
	w.overflowMu.Lock()
	defer w.overflowMu.Unlock()
	return len(w.overflowRows) > 0
}

// addOverflow keeps a row the full queue couldn't take. The queue's own writer
// takes it once the queue is empty, so rows stay in order and a stalled mount
// holds one thread. A full queue means that writer has work, so it will reach
// this row.
func (w *usageWriter) addOverflow(work usageWrite) {
	done := make(chan struct{})
	w.overflowMu.Lock()
	defer w.overflowMu.Unlock()
	w.overflow[done] = struct{}{}
	work.done = done
	w.overflowRows = append(w.overflowRows, work)
	w.wakeForOverflow()
}

// wakeForOverflow covers a writer that emptied the queue between the caller
// seeing it full and keeping the row: an empty item sends it back to the kept
// rows. If the queue holds anything, the writer has work and will reach them,
// and another empty item would only keep the queue from reading empty.
func (w *usageWriter) wakeForOverflow() {
	if len(w.queue) != 0 {
		return
	}
	select {
	case w.queue <- usageWrite{}:
	default:
	}
}

// addBarrier closes done once the rows kept before it have been written.
func (w *usageWriter) addBarrier(done chan struct{}) {
	w.overflowMu.Lock()
	defer w.overflowMu.Unlock()
	w.overflowRows = append(w.overflowRows, usageWrite{done: done})
	w.wakeForOverflow()
}

// usageWriteBatchSize bounds lock ownership and temporary row storage. Only
// already admitted rows are batched; a single call never waits for more work.
const usageWriteBatchSize = 128

// writeOverflow writes the rows kept so far.
func (w *usageWriter) writeOverflow(write func([]usageWrite)) {
	// An older queue marker must not complete a newer overflow barrier ahead
	// of the queued rows it covers. Snapshot only an empty queue, under the
	// admission lock, so no row can enter between the check and the snapshot.
	usageWritersMu.Lock()
	if len(w.queue) != 0 {
		usageWritersMu.Unlock()
		return
	}
	w.overflowMu.Lock()
	rows := w.overflowRows
	w.overflowRows = nil
	w.overflowMu.Unlock()
	usageWritersMu.Unlock()
	for len(rows) > 0 {
		n := min(len(rows), usageWriteBatchSize)
		batch := rows[:n]
		write(batch)
		w.overflowMu.Lock()
		for _, row := range batch {
			delete(w.overflow, row.done)
			close(row.done)
		}
		w.overflowMu.Unlock()
		clear(batch)
		rows = rows[n:]
	}
}

// ReadUsage reads the ledger, OLDEST FIRST, keeping only lines at or after
// `since`. A zero `since` keeps everything.
//
// IT READS THE FILE AND NOT THIS PROCESS'S QUEUE, so a row recorded a moment ago
// may not be here yet ([RecordUsage] hands it to a background writer).
// [FlushUsage] is the door that waits for it, and it is for a process shutting
// down and for a test — a reader on a beat simply sees the row on its next look.
//
// The order is the file's own and not reversed, because every caller of this is
// an aggregation over a window rather than a list somebody scrolls: a series
// wants its days in the order days happen.
//
// IT TOLERATES EVERYTHING A LEDGER CAN BE. A file that is not there is a machine
// that has spent nothing and answers nil with no error — the first run of a new
// install must not be an error path. A line that does not parse is skipped, for
// the task index's reason: two processes appending can in the limit interleave,
// and one bad line must cost one call's record and not the page. A real failure
// to OPEN a file that exists is returned, because that a caller can say
// something about.
func ReadUsage(path string, since time.Time) ([]UsageLine, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	prepareUsage(path)
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	lines, _, err := scanUsage(file, since)
	return lines, err
}

// usageLineBytes bounds one line the reader will hold in memory. A usage row is
// a hundred-odd bytes of numbers and ids; anything past this is a file that has
// been concatenated with something else, and reading it into memory is not a
// service to anybody. Such a line is SKIPPED but still counted as consumed, so
// one absurd row costs its own record and never the offset.
const usageLineBytes = 64 * 1024

// scanUsage reads lines from r and answers them with the count of BYTES it
// consumed in whole lines — which is what makes the tail read in
// [UsageCache.Read] safe. A partial last line (a write caught mid-flight) is not
// counted, so the next read starts at its beginning and reads it whole.
//
// IT COUNTS BYTES AND NOT TOKENS, which is why it reads to the newline itself
// rather than through a bufio.Scanner. A scanner hands back the line with its
// terminator — and a stray carriage return — already stripped, so the caller can
// only GUESS at how much of the file it just consumed; guess wrong by one byte
// and the next tail read starts mid-row and silently loses everything after it.
// The one thing this offset must be is exact.
func scanUsage(reader io.Reader, since time.Time) ([]UsageLine, int64, error) {
	var lines []UsageLine
	var consumed int64
	buffered := bufio.NewReaderSize(reader, 32*1024)
	for {
		raw, err := buffered.ReadString('\n')
		if !strings.HasSuffix(raw, "\n") {
			// The tail of the file with no terminator on it: either the file ends
			// without one, or a writer is mid-append. Either way it is not a whole
			// line, so it is neither parsed nor counted.
			if err != nil && !errors.Is(err, io.EOF) {
				return lines, consumed, err
			}
			return lines, consumed, nil
		}
		consumed += int64(len(raw))
		if len(raw) > usageLineBytes {
			continue
		}
		var line UsageLine
		if json.Unmarshal([]byte(raw), &line) != nil {
			continue
		}
		if line.At.IsZero() {
			continue
		}
		if !since.IsZero() && line.At.Before(since) {
			continue
		}
		lines = append(lines, line)
	}
}

// recordUsageLine is the engine's one door onto the ledger: the figures a
// journal line already carries, plus the four ids that say whose they are.
//
// IT IS CALLED FROM ONE PLACE — [Agent.bank], the door every call's money goes
// through on its way into the session's own meter — so the meter and this file
// can never come to hold different money. A fold passes through that door with
// nothing to write here ([Agent.addFoldedUsage] says why).
//
// THE GRAIN IS ONE CALL. It used to be one TURN, written at the seal, and a turn
// that never sealed was money the meter had and this file never got (issue
// #269). The seal now stamps the transcript alone.
//
// The record is made outside a.mu for [Agent.sealTurn]'s reason: nothing that
// can touch a file belongs under the agent's lock, and although the write itself
// now happens on a writer goroutine ([RecordUsage]), the lock is still released
// before the hand-off so no reader of the session's totals ever queues behind
// the ledger at all.
func (a *Agent) recordUsageLine(call bankedCall) error {
	used := call.used
	if used.Input == 0 && used.Output == 0 && used.CostUSD == 0 && !call.unpriced {
		return nil
	}
	path := a.config.usageLedger
	a.mu.Lock()
	session := a.sessionID()
	a.mu.Unlock()
	now := time.Now()
	line := UsageLine{
		ID:              newUsageRowID(),
		GenerationID:    strings.TrimSpace(call.generationID),
		Unbilled:        call.unpriced,
		At:              now,
		Day:             now.Local().Format(usageDayLayout),
		Model:           strings.TrimSpace(call.model),
		ModelRequested:  requestedModel(call.requested, call.model),
		Calls:           used.Calls,
		Input:           used.Input,
		Output:          used.Output,
		CacheRead:       used.CacheRead,
		USD:             used.CostUSD,
		Empty:           used.EmptyReflex > 0,
		Reconciled:      call.reconciled,
		Price:           usagePrice(used.CostUSD, call.price),
		LibraryActivity: call.libraryActivity,

		Session: session,
		Run:     call.run,
		// The node this row belongs to: the node this agent IS, or — for a
		// checker, which is not the node — the node it CHECKS
		// ([Config.checksNode]). The two are never both set, and the figure is
		// spelled the way [TaskIndexEntry.ID] spells it so the two join.
		Task: a.usageNode(),
		// The conversation the work is rooted in, which is nothing at all in a
		// conversation: Session above is already that answer, and writing it
		// twice would be the one-source-of-truth law broken on the same row.
		Root:       strings.TrimSpace(a.config.rootSession),
		Automation: strings.TrimSpace(a.config.automationID),
		Workspace:  strings.TrimSpace(a.config.Workspace),
		FactoryJob: a.factoryJobName(),
	}

	// THE ROW'S TWO NAMES GO ON THROUGH ONE DOOR ([TagUsage]), and the seat
	// is argued in only where it is known outright: an agent's own turns bill
	// to the seat [SeatOfAgent] answers for the kind this agent is — talk on a
	// conversation, worker on a node, high on the checker and a repair round —
	// and every other row falls back to the role's own tier. That fallback is
	// the errand's word when the call went through the registry and nobody's
	// word at all when it resolved its model elsewhere (a media pin, a tool
	// ask), which is exactly the row the emptiness law wants: as wide as it
	// was, and saying "nobody said" where nobody did.
	seat := Seat("")
	if call.turn {
		seat, _ = SeatOfAgent(a.agentKind())
	}
	if call.unpriced {
		countUnbilledCall()
	}
	line = TagUsage(line, roles.Role(call.role), seat)
	line = withUsageBilling(line, call.billing)
	if remote := call.remote; remote != nil {
		line.SharedID = true
		line.Task, line.Computer, line.RemoteEvent = remote.Task, remote.Computer, remote.Event
		line.CallID = remote.CallID
		line.Seat = remote.Seat
		return appendRemoteUsage(path, line)
	}

	// THE LANE HALF OF THE LINE GOES ON THROUGH ONE DOOR, and it comes in as an
	// argument rather than being read from anywhere here — because the only
	// honest source for it is the request this row is about, and by the time a
	// row is written that request is over. [runTurn] watches its own stream into
	// a [laneWitness] and hands what it saw down; an errand that made a call of
	// its own passes nothing, because nothing watched THAT call and a turn's
	// lane on an errand's row would be a measurement of one thing filed against
	// another.
	//
	// Under the emptiness law an unwatched call therefore writes all five
	// absent, which is the true sentence "nobody said" rather than a zero
	// somebody reads as a figure.
	RecordUsage(path, usageFromResponse(line, call.lane.Lane, call.lane.TTFT, call.lane.Gen, call.lane.Output, call.lane.Hedged, call.lane.Waste))
	procexec.NoteModelCall(a.config.seat(), modelCallOf(line, call.used))

	// BESIDE THE LEDGER ROW, the plan store's own charge: a bash-belt worker
	// with a plan task writes the same call into the run's spend ledger
	// (plandb_plan.go), so the store's per-project rollup is the whole run's
	// bill and this ledger row only ever one worker's share of it. The gate is
	// the belt's, and the write is best-effort and off the call's road.
	if a.config.mayBashBelt() {
		a.recordPlanSpend(used, call.model)
	}
	return nil
}

// usageTaskID spells a node's id the way the task index spells it, and answers
// nothing at all for a conversation — where "0" would be a node that does not
// exist rather than the absence of one.
func usageTaskID(id uint64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatUint(id, 10)
}

// usageNode is the node a usage row is filed under. A checker is NOT the node
// and carries the one it reads in [Config.checksNode]; every other agent IS its
// node, in [Config.taskID], or is a conversation with neither. The two fields
// are never both set, so which one answers is a fact about what the agent is.
func (a *Agent) usageNode() string {
	if a.config.checksNode != 0 {
		return usageTaskID(a.config.checksNode)
	}
	return usageTaskID(a.config.taskID)
}

// UsageCache is the ledger read the way home may call it: as often as it likes.
//
// THE PROBLEM IT SOLVES IS NOT THE FIRST READ, IT IS THE THOUSANDTH. Home's
// clock beats every three seconds, and this file grows by a line on every model
// call — so a cache keyed on "has the file changed" would find that it HAS,
// after every single turn, and re-parse a year of spending to learn about one
// new line. So the cache is keyed on how far it has already read: an unchanged
// file answers from memory, a GROWN file is read from where the last read
// stopped, and a file that is not the one it was reading is read again from the
// beginning.
//
// "NOT THE ONE IT WAS READING" IS AN IDENTITY QUESTION AND NOT A SIZE ONE. A
// ledger that is rotated away and replaced grows back, and a cache that asked
// only "is it shorter than what I have parsed" would meet the replacement after
// it had passed that mark, keep the rows of a file that is gone, and seek into
// the new one past a prefix it never read — two ledgers added together, with
// somebody else's morning missing out of the middle. So the cache remembers WHICH
// file it read ([os.SameFile], which is the device and inode the filesystem
// reports) and how long it was, and it starts over the moment either says this
// is a different file or a shorter one.
//
// It holds every line it has ever parsed, which is the one thing that makes the
// tail read possible. That is bounded by [usageCacheLines]: past it the oldest
// are dropped and the cache says so ([UsageCache.Full]), because a page drawing
// a fortnight must not be the reason a long-lived window grows without end.
//
// A zero UsageCache is ready to use. It is NOT safe for concurrent use: it is
// held by one surface and read on that surface's own goroutine, which is where
// every reader of it lives.
type UsageCache struct {
	// Path is the ledger this cache is over. Empty means [UsageLedgerPath].
	Path string

	lines []UsageLine
	// read is how many bytes of whole lines have been parsed, and size/mod are
	// the file as it stood when that was true.
	read int64
	size int64
	mod  time.Time
	// info is the file those figures are about — kept whole rather than as a
	// device and an inode of this cache's own choosing, because [os.SameFile] is
	// the one comparison that is right on every filesystem Go runs on.
	info os.FileInfo
	// loaded says a first read has happened, so that a genuinely empty ledger is
	// distinguishable from one nobody has looked at yet.
	loaded bool
	full   bool
}

// usageCacheLines bounds what one cache holds in memory. Two hundred thousand
// lines is several years of heavy use at a few hundred bytes each — tens of
// megabytes at the very top, and a bound that exists so an always-open window
// cannot grow without one.
const usageCacheLines = 200_000

// Read answers every line at or after `since`, re-reading the file only where
// it has actually changed.
//
// Errors are answered BESIDE the lines and never instead of them, for
// [scanUsage]'s reason. A caller that only wants the figures may ignore the
// error entirely; a caller that wants to say "some of this could not be read"
// has it.
func (c *UsageCache) Read(since time.Time) ([]UsageLine, error) {
	path := strings.TrimSpace(c.Path)
	if path == "" {
		path = UsageLedgerPath()
	}
	prepareUsage(path)
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// A machine that has spent nothing. The cache remembers that it looked,
		// so a ledger that appears later is picked up on the next beat.
		c.lines, c.read, c.size, c.mod, c.info, c.loaded = nil, 0, 0, time.Time{}, nil, true
		return nil, nil
	case err != nil:
		return c.since(since), err
	}
	// SAME FILE is asked FIRST, and it is asked here as well as below: a
	// replacement that happens to have the size and the modification time of the
	// file it replaced would otherwise be answered out of memory forever.
	same := c.loaded && c.info != nil && os.SameFile(info, c.info)
	if same && info.Size() == c.size && info.ModTime().Equal(c.mod) {
		return c.since(since), nil
	}
	if !same || info.Size() < c.size || info.Size() < c.read {
		// Either a different file wearing the same name, or the same one
		// truncated back under what we have already read. Nothing held is about
		// it, and the read starts at nothing — which is also what keeps the seek
		// below from ever landing past a prefix this cache did not read.
		c.lines, c.read, c.full = nil, 0, false
	}
	file, err := os.Open(path)
	if err != nil {
		return c.since(since), err
	}
	defer file.Close()
	// THE FILE THAT WAS STAT'ED AND THE FILE THAT IS OPEN NEED NOT BE THE SAME
	// ONE — a rotation can land between the two calls — so identity is asked
	// again, of the descriptor actually about to be read. What this protects is
	// the seek: reading from an offset into a file whose first bytes this cache
	// never saw would lose that prefix silently and forever.
	if opened, err := file.Stat(); err == nil {
		if c.read > 0 && (c.info == nil || !os.SameFile(opened, c.info) || opened.Size() < c.read) {
			c.lines, c.read, c.full = nil, 0, false
		}
		info = opened
	}
	if c.read > 0 {
		if _, err := file.Seek(c.read, io.SeekStart); err != nil {
			// A seek that fails leaves the cache exactly as it was rather than
			// half-advanced; the next beat tries again from the same offset.
			return c.since(since), err
		}
	}
	// The TAIL is read with no floor: a cache that filtered on the way in could
	// never answer a question about a window older than the first one it was
	// asked. The floor is applied on the way out, over what is held.
	fresh, consumed, scanErr := scanUsage(file, time.Time{})
	c.lines = append(c.lines, fresh...)
	c.read += consumed
	c.size, c.mod, c.info, c.loaded = info.Size(), info.ModTime(), info, true
	if len(c.lines) > usageCacheLines {
		c.lines = c.lines[len(c.lines)-usageCacheLines:]
		c.full = true
	}
	return c.since(since), scanErr
}

// Full says the cache has dropped its oldest lines to stay inside its bound, so
// a total taken from it is a total over what it still holds. A page quoting an
// all-time figure has to say so; a page drawing a fortnight never has to care.
func (c *UsageCache) Full() bool { return c.full }

// since is the held lines at or after a floor. A zero floor shares the backing
// array, which is the ordinary case and the whole slice.
//
// IT IS A FILTER AND NOT A PREFIX CUT, and the difference is the point. The file
// is APPENDED in the order writes land, which is not the order the rows are
// stamped: a second process can journal a call at 09:00 and reach the file after
// this one's 10:00 row is already in it — its own turn ran in between — and two
// processes writing one machine-wide ledger is the ordinary case here, not a
// pathological one. A floor implemented as "cut at the first row that is not
// below it" would meet that 10:00 row first and hand back the 09:00 row sitting
// behind it as though it were inside the window. So every row is asked.
func (c *UsageCache) since(floor time.Time) []UsageLine {
	if floor.IsZero() {
		return c.lines
	}
	kept := make([]UsageLine, 0, len(c.lines))
	for _, line := range c.lines {
		if !line.At.Before(floor) {
			kept = append(kept, line)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// RecordUnbilledCall keeps the missing receipt on disk with its owner. The
// marker carries no invented money or token count and survives process restart.
func RecordUnbilledCall(path string, line UsageLine) {
	countUnbilledCall()
	line.Unbilled = true
	line.Kind = procexec.UnbilledMarkerKind
	line.SharedID = true
	RecordUsage(path, line)
}

// recordUnbilledReceipt uses the same ownership fields as an ordinary usage row.
func (a *Agent) recordUnbilledReceipt(receipt provider.Reconciled, activity string) {
	path := a.config.usageLedger
	a.mu.Lock()
	owner := a.sessionID()
	a.mu.Unlock()
	line := UsageLine{
		ID: newUsageRowID(), Kind: procexec.UnbilledMarkerKind, Unbilled: true,
		GenerationID: strings.TrimSpace(receipt.Ref),
		Session:      owner, Model: receipt.Model, Role: receipt.Tag, Task: usageTaskID(a.config.taskID),
		Root: a.config.rootSession, Automation: a.config.automationID, Workspace: a.config.Workspace,
		FactoryJob: a.factoryJobName(), LibraryActivity: activity,
	}
	line = withUsageBilling(line, receipt.Billing)
	RecordUnbilledCall(path, line)
	procexec.NoteModelCall(a.config.seat(), modelCallOf(line, Usage{}))
}

// modelCallOf is the receipt's word for one ledger row: the same call, seen
// from the seat that seals the turn it was made in.
func modelCallOf(line UsageLine, used Usage) procexec.ModelCall {
	id := UsageCallID(line)
	return procexec.ModelCall{
		ID: id, CallID: id, Model: line.Model, Role: line.Role,
		Kind: line.Kind, Billing: line.Billing, BillingBasis: line.BillingBasis, Unbilled: line.Unbilled, FactoryJob: line.FactoryJob,
		TokensIn: line.Input, TokensOut: line.Output, TokensCached: used.CacheRead,
		CostMicroUSD: int64(math.Round(line.USD * microPerUSD)),
	}
}

// microPerUSD is the receipt's money unit: whole millionths of a dollar.
const microPerUSD = 1e6

// modelCalls preserves the legacy default without inventing a call for a marker.
func (line UsageLine) modelCalls() int {
	if line.Kind == procexec.UnbilledMarkerKind {
		return 0
	}
	return max(line.Calls, 1)
}

// TranscriptCacheReads returns the cached prompt tokens recorded in a
// conversation's journal at path, grouped by the model each row named.
func TranscriptCacheReads(path string) map[string]int {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var (
		reads      map[string]int
		remoteSeen map[string]bool
	)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.Contains(line, []byte(`"cacheRead"`)) {
			continue
		}
		var entry sessionEntry
		if json.Unmarshal(line, &entry) != nil {
			continue
		}
		switch entry.Type {
		case "usage":
			used := entry.Usage
			if used == nil || used.CacheRead <= 0 {
				continue
			}
			if used.RemoteEvent != "" {
				if remoteSeen[used.RemoteEvent] {
					continue
				}
				if remoteSeen == nil {
					remoteSeen = make(map[string]bool)
				}
				remoteSeen[used.RemoteEvent] = true
			}
			if reads == nil {
				reads = make(map[string]int)
			}
			reads[strings.TrimSpace(used.Model)] += used.CacheRead
		case "call":
			call := entry.Call
			if call == nil || call.Arm == "" || call.CacheRead <= 0 {
				continue
			}
			if reads == nil {
				reads = make(map[string]int)
			}
			reads[strings.TrimSpace(call.Model)] += call.CacheRead
		}
	}
	return reads
}

// requestedModel is what a row records as asked for: the asked id when it is
// not the one that answered, and nothing when they agree.
func requestedModel(requested, answered string) string {
	requested = strings.TrimSpace(requested)
	if requested == strings.TrimSpace(answered) {
		return ""
	}
	return requested
}

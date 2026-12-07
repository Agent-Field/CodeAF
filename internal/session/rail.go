package session

// The session's spend rail.
//
// One number, checked in one place: before a turn starts. Everything about it
// follows from where the check sits.
//
//   - IT NEVER CUTS A TURN IN HALF. A turn that has crossed the line mid-work
//     finishes: the model has files open and a tool batch in flight, and a
//     session killed between an assistant's tool_calls and their results is a
//     transcript no provider will accept back. The rail stops the NEXT turn.
//
//   - IT READS THE JOURNALED FIGURE. The check is against the session's own
//     accumulated Usage — the provider's own cost numbers, folded in per
//     response — so it is exact rather than an estimate of what a turn might
//     cost. A rail that guessed at the next turn's price would refuse turns that
//     would have been free.
//
//   - IT REFUSES BEFORE IT RECORDS. A refused turn does no work at all: the
//     message is not journaled, no request is sent, no tool runs. The person's
//     text is theirs to send again once they raise the rail, which is the only
//     honest thing to do with a message the session never answered.
//
// The daily budget in internal/config is a different rail for a different
// scope — every job on the machine, over a day. This one is one conversation's
// own ceiling, and it is off by default (SpendRailUSD 0).

import (
	"errors"
	"fmt"
	"math"

	"github.com/Agent-Field/codeaf/internal/config"
)

// SetSpendRail binds a setting written in an open chat before the next turn
// or delegated run reads the ceiling. In-flight work keeps its admitted limit.
func (a *Agent) SetSpendRail(usd float64) error {
	if usd < 0 || math.IsNaN(usd) || math.IsInf(usd, 0) {
		return fmt.Errorf("conversation limit must be a finite non-negative amount")
	}
	a.liveSpendRail.Store(math.Float64bits(usd))
	a.liveSpendRailSet.Store(true)
	return nil
}

// ResetSpendRail restores the limit the session inherited when it opened.
func (a *Agent) ResetSpendRail() error {
	a.liveSpendRailSet.Store(false)
	return nil
}

// SpendRail is the conversation limit this session checks its next turn
// against, and zero for none: the figure a surface last bound, or the one the
// session was built with. It is the engine's own fact, so a surface that keeps
// a record of its own can say what is actually in force rather than what it
// meant to bind.
func (a *Agent) SpendRail() float64 { return a.spendRailUSD() }

func (a *Agent) spendRailUSD() float64 {
	if a.liveSpendRailSet.Load() {
		return math.Float64frombits(a.liveSpendRail.Load())
	}
	return a.config.SpendRailUSD
}

// dailyCeilingUSD is the machine-wide daily limit this session is held to, and
// zero when there is none.
//
// A ROOT reads its profile live, including the ordinary empty default-profile
// path, so a `/budget day` change takes effect on the next check. A WORKER reads
// its parent's authority without gaining the profile's settings door.
// [Config.DailyBudgetResolved] distinguishes that authority from an unset root
// field; neither an empty path nor a zero amount can make that distinction.
func (a *Agent) dailyCeilingUSD() float64 {
	daily, err := a.config.dailyCeiling()
	if err != nil {
		return 0
	}
	return daily
}

// dailyCeiling keeps the profile's read error for every paid-call gate, so
// unreadable spending authority cannot silently become an unlimited allowance.
// Reading the budget fields in place avoids copying the sources a session may
// be replacing while its budget watcher runs.
func (c *Config) dailyCeiling() (float64, error) {
	if c.dailyBudgetAuthority != nil {
		return c.dailyBudgetAuthority()
	}
	if c.DailyBudgetResolved {
		return c.DailyBudgetUSD, nil
	}
	return config.DailyBudgetUSDAt(c.ProfileDir)
}

// dailyCeiling follows the owner's live authority for active-work checks.
func (a *Agent) dailyCeiling() (float64, error) { return a.config.dailyCeiling() }

// DailyLimitReachedAt gives process-owned calls the shared gate without
// requiring their caller to construct a session configuration.
func DailyLimitReachedAt(profileDir string, preauthorized bool) error {
	return DailyLimitReached(Config{ProfileDir: profileDir, SpendPreauthorized: preauthorized})
}

// DailyLimitReached checks the same live daily ceiling for turns and background
// calls. Held spend includes completed calls not yet visible in the ledger.
// Preauthorization lifts only this ceiling; task and conversation limits remain.
func DailyLimitReached(c Config, held ...float64) error {
	if c.SpendPreauthorized {
		return nil
	}
	daily, err := c.dailyCeiling()
	if err != nil {
		return spendUnverified{said: fmt.Sprintf("daily limit could not be read: %v · /budget day sets it", err)}
	}
	if daily <= 0 {
		return nil
	}
	spent, err := spentTodayOnLedgerChecked()
	if err != nil {
		return spendUnverified{said: spendAccountingUnread}
	}
	for _, amount := range held {
		spent = max(spent, amount)
	}
	if spent < daily {
		return nil
	}
	return spendRailReached{daily: true, said: fmt.Sprintf(
		"daily limit reached · %s spent of %s · /budget day changes it",
		railMoney(spent), railMoney(daily))}
}

// ErrSpendRail is what a refused turn carries in its EventError. It is a named
// sentinel so a surface can match it with errors.Is and say the one thing worth
// saying — the rail, not a provider fault — instead of matching on words.
var ErrSpendRail = errors.New("session: the spend rail was reached")

// railBlockLocked reports why a turn may not start, or nil. It is called with
// a.mu held, from the one place turns begin.
func (a *Agent) railBlockLocked() error {
	if err := a.launchBudgetBlockLocked(); err != nil {
		return err
	}
	// THE DAILY CEILING BINDS EVERY TURN-STARTING PATH, not interactive chat
	// alone. It is the machine-wide limit over a day (internal/config), so a task
	// node's runner (InTask) and the home errand (Errand) are held to it exactly
	// as a chat turn is: a conversation that has spent the day's allowance must
	// start no new work, however the work was asked for. Checking it here rather
	// than only in the crew guard is what closes the two roads that had no guard
	// behind them - a task under `--one-model`, which has no crew, and an InTask
	// turn, which skipped this block. It is a CEILING READ and never a tally, so
	// a path already guarded by the crew's own day cap is refused in two places,
	// never charged twice (#1546).
	//
	// `--yes-spend` / `CODEAF_PREAUTHORIZE_SPEND=1` is the person's standing
	// permission to spend past the day, carried into workers as [Config.SpendPreauthorized];
	// it lifts THIS limit and nothing else, the same authority `doSpendGuard`
	// lifts from the crew guard (cmd/codeaf's do.go). A per-conversation or
	// per-task limit stays in force below.
	var held float64
	if a.crewDayHeld != nil {
		held = a.crewDayHeld.Total()
	}
	if err := DailyLimitReached(a.config, held); err != nil {
		return err
	}
	// A FACTORY JOB'S OWN CONVERSATION STOPS AT THE JOB'S BUDGET, the way a
	// step does: the job's figure is everything done for it, this chat's
	// turns included, and its line names the door that raises it.
	if chat := a.jobBudgetOf(); chat != nil {
		if said := chat.Refusal(); said != "" {
			return spendRailReached{said: said}
		}
	}
	rail := a.spendRailUSD()
	if rail <= 0 {
		return nil
	}
	spent := a.usage.CostUSD
	if spent < rail {
		return nil
	}
	// THE TRIP LINE NAMES THE LIMIT, THE FIGURE AND THE DOOR, in one line, and
	// says nothing about it twice.
	//
	// It says `limit` and not `rail`: the machinery's word is this file's and the
	// person's word is theirs. And it names `/budget` rather than a bare letter,
	// with its scope, because an amount without one changes only the daily limit.
	// The person reading this is standing in front of a message box —
	// their refused message is still in it, theirs to send again — and every
	// printable key there belongs to that box. A door a refusal names has to be
	// one that works from where the refusal is read.
	return spendRailReached{said: fmt.Sprintf(
		"conversation limit reached · %s spent of %s · /budget conversation changes it",
		railMoney(spent), railMoney(rail))}
}

func dailyLimitReached(spent, capUSD float64) error {
	return spendRailReached{daily: true, said: fmt.Sprintf("daily limit reached · %s spent of %s · /budget day changes it", railMoney(spent), railMoney(capUSD))}
}

// spendRailReached is the refused turn's error, and it exists for ONE reason:
// the sentinel's own words must not reach a person.
//
// `fmt.Errorf("%w: …", ErrSpendRail, …)` prints the sentinel in front of the
// sentence, so what a person read on the refused turn was `session: the spend
// rail was reached: conversation limit reached · …` — the machinery's name for
// the mechanism, twice, over the sentence written for them. A sentinel is
// matched with [errors.Is] and never read, so it says nothing here: this type
// carries the sentence, unwraps to the sentinel, and every existing
// `errors.Is(err, ErrSpendRail)` is unchanged.
//
// daily marks the refusal of today's limit over every conversation on the
// machine, which is the one a factory step names as its own stop
// ([IsDailyLimit]).
type spendRailReached struct {
	said  string
	daily bool
}

func (e spendRailReached) Error() string { return e.said }
func (e spendRailReached) Unwrap() error { return ErrSpendRail }

// IsDailyLimit says whether err is a turn refused by today's spending limit,
// as against this conversation's own. A factory step stopped by it says
// `today's spend limit stopped this step` rather than that it never reported
// (internal/factory/run's chatstage.go), so the two must be told apart by
// what refused the turn and never by its words.
func IsDailyLimit(err error) bool {
	var reached spendRailReached
	return errors.As(err, &reached) && reached.daily
}

// railMoney writes a figure the way money is written on this line: whole dollars
// when the figure is whole, cents when it is not, and four decimals under a cent
// — because `$0.00 spent of $0.00` is a refusal that names no figure at all,
// which is the one thing a refusal has to do.
func railMoney(usd float64) string {
	switch {
	case usd == float64(int64(usd)):
		return fmt.Sprintf("$%d", int64(usd))
	case usd < 0.01:
		return fmt.Sprintf("$%.4f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// railCap holds a run's fuel tank to the session's own rail.
//
// THE RAIL IS A CEILING ON EVERYTHING THIS SESSION SPENDS, and an adaptive run
// is the one thing it starts that spends money somewhere the rail cannot see: a
// run's nodes are child agents with tanks of their own, and [Agent.railBlockLocked]
// only ever stops the NEXT turn of this conversation. So a session that was given
// a cap hands out no tank larger than that cap, and the run's own gate — which
// finishes what is in flight, starts nothing new and asks the person for more
// (internal/orchestrate's Charge) — is where the figure is actually honoured.
//
// A session with no rail changes nothing: the caller's tank is the caller's, and
// zero there still means the run nobody bounded.
func (a *Agent) railCap(asked float64) float64 {
	rail := a.spendRailUSD()
	if launch := a.interactiveBudget().USD; launch > 0 && (rail <= 0 || launch < rail) {
		rail = launch
	}
	if rail <= 0 {
		return asked
	}
	if asked <= 0 || asked > rail {
		return rail
	}
	return asked
}

// ErrSpendUnverified names unavailable accounting, distinct from a reached cap.
var ErrSpendUnverified = errors.New("spending could not be verified")

type spendUnverified struct{ said string }

func (e spendUnverified) Error() string { return e.said }
func (e spendUnverified) Unwrap() error { return ErrSpendUnverified }

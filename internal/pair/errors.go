package pair

// ONE SENTENCE, NAMING THE THING THAT IS WRONG. Never a stack trace, never a
// hang, and never a sentence that covers two different causes.
//
// This matters more here than almost anywhere else in codeaf, because `--at`
// has four completely different ways to not work and a person cannot tell them
// apart by looking: there is no relay set up; the relay is not answering; the
// machine is not connected to it; this device was never let in. Each one has a
// different next step, and a shrug that covered all four would send somebody
// to check their wifi when the answer was `codeaf serve`.
//
// THE RELAY SERVICE IS NOT DEPLOYED YET, and the first of these is therefore
// the sentence most people will meet. It says what to do about it rather than
// apologising: `--host` over ssh works today and is not going anywhere.

import (
	"errors"
	"fmt"
	"github.com/Agent-Field/codeaf/internal/syncwords"
	"time"
)

// The facts, so a caller can tell them apart before phrasing them.
var (
	// ErrNoRelay is this machine having no relay address at all.
	ErrNoRelay = errors.New("pair: no relay is configured")
	// ErrNotPaired is this device never having been let in to that machine.
	ErrNotPaired = errors.New("pair: this device is not paired with that machine")
	// ErrWrongCode is the pairing code not matching.
	ErrWrongCode = errors.New("pair: that pairing code is not the one shown there")
	// ErrNotThatMachine is a completed dial to something that does not hold
	// the key this device pinned.
	ErrNotThatMachine = errors.New("pair: that is not the machine this device paired with")
	// ErrNotConnected means the service answered but the machine has not registered.
	ErrNotConnected = errors.New("pair: machine is not connected")
	// ErrNoAnswer is a handshake that got no reply at all.
	ErrNoAnswer = errors.New("pair: that machine did not answer the handshake")
)

// NoRelay is the first sentence: nothing is configured.
func NoRelay(name string) error {
	return fmt.Errorf("no relay is set up on this machine, so --at has nowhere to look for %s — set %s to a relay, or reach that machine with --host over ssh", name, RelayEnv)
}

// Unreachable is the second: something is configured and it is not answering.
func Unreachable(service string) error {
	return errors.New(syncwords.Unreachable(service))
}

// NoDoor is a service that answers but cannot connect machines: one that only
// syncs chats, or one from before machines could register with it.
func NoDoor(service string) error {
	return fmt.Errorf("%s, or reach that machine with --host over ssh", NoDoorForServe(service))
}

// NotConnected is the third: the relay is fine and that machine is not there.
func NotConnected(name string) error {
	return notConnectedError{name: name}
}

// NotPaired is the fourth: this device has never been let in.
func NotPaired(name string) error {
	return fmt.Errorf("this device is not paired with %s — run `codeaf serve` on that machine, then run this command again and type the code it shows", name)
}

// WrongCode is the pairing code being wrong, said with the fact that makes it
// worth trying again.
func WrongCode(name string) error {
	return fmt.Errorf("that is not the code shown on %s — read it again, and note that it is only good for %d minutes", name, int(CodeValidFor/time.Minute))
}

// NotThatMachine is the pinned key not matching. It is the sentence that says
// the safety property held: the connection stopped rather than opening.
func NotThatMachine(name string) error {
	return fmt.Errorf("whatever is answering to %s is not the machine this device paired with, so nothing was sent — pair again from that machine if it was rebuilt", name)
}

// NoAnswer is the other shape the same protection takes.
//
// A MACHINE THAT IS NOT THE ONE THIS DEVICE PAIRED WITH CANNOT EVEN READ THE
// FIRST MESSAGE, so it does not answer at all — and neither does a connection
// that dropped. The two are one event from this side and this sentence covers
// both truthfully, because the fact that matters is the same either way:
// nothing of the conversation left this device.
func NoAnswer(name string) error {
	return fmt.Errorf("%s did not answer this device's handshake, so nothing was sent — if that machine was rebuilt it has a new key and this device has to pair with it again", name)
}

// Busy is the relay turning connections away.
func Busy() error {
	return errors.New("the relay is turning connections away right now — try again in a minute")
}

// Stopped is what a machine says to a device it no longer lets in. It travels
// inside the encryption, so it is this machine's own words and not the relay's.
func Stopped() string {
	return "this device has been stopped on that machine — pair it again from there"
}

// notWrittenDown marks the one pairing failure that is this machine's own disk
// rather than the digits somebody typed.
//
// IT NEVER LEAVES THIS MACHINE. The last message of the pairing carries a key
// and a name and has carried nothing else in any build, so there is no sentence
// a machine can put on the wire here without changing what that message is; a
// machine that cannot write the pairing down therefore hangs up, exactly as it
// does for a wrong code. What this type is for is the other end of that: the
// line printed on the screen of the machine somebody is actually sitting at,
// which is where a full disk or a bad path can be acted on, and which would
// otherwise have said the person mistyped six digits.
type notWrittenDown struct{ err error }

func (n notWrittenDown) Error() string { return n.err.Error() }
func (n notWrittenDown) Unwrap() error { return n.err }

// ── pairing a person's chats, and the join words ────────────────────────────
//
// The same rule as above: one sentence, naming the thing that is wrong, and the
// next step where there is one. These are the sentences themselves, because a
// caller that wants to tell them apart uses errors.Is and one that wants to
// show them prints them.

var (
	// ErrCodeShape is a typed code that cannot be a code.
	ErrCodeShape = errors.New("a pairing code looks like 42-715-302: digits, with dashes or spaces if you like")
	// ErrCodeDidNotWork is the wrong code, or a code that ran out.
	ErrCodeDidNotWork = errors.New("that code did not work, or it timed out; ask for a new one")
	// ErrRefused is the person on the other device saying no, or saying nothing.
	ErrRefused = errors.New("refused on the other device")
	// ErrNothingWaiting is a nameplate nothing is waiting under, with the plate after it.
	ErrNothingWaiting = errors.New("no pairing is waiting")
	// ErrStopped is the other device leaving before the pairing began.
	ErrStopped = errors.New("the other device stopped pairing; run /pair there again")
	// ErrSomeoneElse is a mailbox another device already joined.
	ErrSomeoneElse = errors.New("someone else used that code")
	// ErrDidNotFinish is a pairing that ran out of time part way.
	ErrDidNotFinish = errors.New("the pairing did not finish; nothing was changed")
	// ErrNotConfirmed is a pairing whose answer went out and whose joining
	// device never said it kept it: it refused what it was sent, it stopped, or
	// its word was lost. The answer carried the whole identity and may have
	// arrived, so this is never said as nothing having been shared: the sentence
	// points at the other device, which knows how it ended ([NotConfirmedBy]).
	ErrNotConfirmed = errors.New("the other device did not confirm the pairing")
	// ErrOffering is a second code asked for while one is showing.
	ErrOffering = errors.New("a pairing code is already showing on this computer")
	// ErrBadGrant is what arrived as a grant and could not be used.
	ErrBadGrant = errors.New("what the other device sent could not be read; nothing was changed")
	// ErrSyncOff is a person who has turned the relay off.
	ErrSyncOff = errors.New("sync is off (CODEAF_SYNC_URL=off); pairing needs the relay")
	// ErrNoSync is a person with no relay set at all.
	ErrNoSync = errors.New("no relay is set, so there is nowhere to pair through: set CODEAF_SYNC_URL to its address, or pass --via <address>")
	// ErrRelayBusy is a relay at one of its global caps.
	ErrRelayBusy = errors.New("sync is full right now; try again in a few minutes")
	// ErrRelayTooOld is a relay that does not know pairing yet.
	ErrRelayTooOld = errors.New("that relay is too old for pairing")
	// ErrDifferentChats is a computer that already has chats of its own.
	ErrDifferentChats = errors.New("this computer has local work, so nothing was changed. To pair it anyway, run this again with --replace: local chats stay on this computer but no longer sync; shared memories and settings are cleared")
	// ErrAlreadyPaired is a computer that already holds the chats being offered.
	ErrAlreadyPaired = errors.New(AlreadyPairedLine)
	// ErrCannotReach is a relay that does not answer, with its host after it.
	ErrCannotReach = errors.New("cannot reach")
	// ErrTooManyPairings is a network that asked for too many codes in an hour.
	ErrTooManyPairings = errors.New("too many pairings from this network")
)

// NotConfirmedBy is [ErrNotConfirmed] naming the joining device, because that
// device's screen is where a person can see whether it joined and why not.
func NotConfirmedBy(label string) error { return notConfirmedError{label: label} }

// UnconfirmedBy answers the joining device a pairing was not confirmed by, for
// a screen that words the sentence itself.
func UnconfirmedBy(err error) (string, bool) {
	var e notConfirmedError
	if errors.As(err, &e) {
		return e.label, true
	}
	return "", false
}

type notConfirmedError struct{ label string }

func (e notConfirmedError) Error() string {
	return "pairing was not confirmed by " + e.label + "; check that computer to see whether it joined"
}
func (e notConfirmedError) Unwrap() error { return ErrNotConfirmed }

// NothingWaitingUnder is the sentence for a nameplate that is unknown or over,
// the same words for both because the person's next step is the same.
func NothingWaitingUnder(plate string) error {
	return fmt.Errorf("%w under %s", ErrNothingWaiting, plate)
}

// CannotReachHost names the relay that did not answer.
func CannotReachHost(host string) error {
	return cannotReachError{syncwords.Unreachable(host)}
}

// TooManyFor says how long until a network may ask again.
func TooManyFor(wait time.Duration) error {
	return fmt.Errorf("%w; wait %d min", ErrTooManyPairings, int((wait+time.Minute-1)/time.Minute))
}

// ── joining by link ──────────────────────────────────────────────────────────

var (
	// ErrLinkShape is typed text that is neither a pairing link nor a code.
	ErrLinkShape = errors.New("that is not a codeaf pairing link or code; it looks like https://codeaf.agentfield.ai/p/k7m2q9xd#... or k7m2q9xd.<key>")
	// ErrLinkExpired is a request nobody answered in time.
	ErrLinkExpired = errors.New("the link ran out before anyone approved it; run `codeaf pair` again for a new one")
	// ErrLinkDeclined is a person on another device saying no.
	ErrLinkDeclined = errors.New("the request was declined on your other device; run `codeaf pair` to ask again")
	// ErrLinkGone is a link that is not waiting any more, for any reason.
	ErrLinkGone = errors.New("that link is not waiting any more; run `codeaf pair` on the new device for a fresh one")
	// ErrLinkDecided is a request that was already answered the other way.
	ErrLinkDecided = errors.New("that request was already answered")
	// ErrCheckMismatch is a request whose check number does not fit its key.
	ErrCheckMismatch = errors.New("the check number does not fit that device, so nothing was approved")
	// ErrLinkKeyless is a 10-character phone pairing token typed without its key suffix.
	ErrLinkKeyless = errors.New("that link has no key; copy the whole link from the phone")
	// ErrBindMismatch is a client-class request whose class, code length, device id or MAC does not match its token.
	ErrBindMismatch = errors.New("that request does not match its link. Nothing was approved.")
	// ErrInviteShape is text that is not a `codeaf phone` invite link.
	ErrInviteShape = errors.New("that is not a WorkAF invite link")
	// ErrInviteMisused is a phone request under an invite's code without its key.
	ErrInviteMisused = errors.New("a device used this invite's code without the link. Nothing was paired. Run codeaf phone again.")
	// ErrInviteExpired is an invite nobody opened in time.
	ErrInviteExpired = errors.New("this invite expired. Run codeaf phone again.")
	// ErrSetupLinkShape is text that does not satisfy the workaf://setup?v=1&sync=... grammar.
	ErrSetupLinkShape = errors.New("that is not a codeaf setup link")
	// ErrNoExecutorCard is a client approval called before the computer has supplied its signed card provider.
	ErrNoExecutorCard = errors.New("this computer has no phone card ready yet; open codeaf and approve again")
	// ErrNoFabricClient is a client approval called without a signed fabric client.
	ErrNoFabricClient = errors.New("this computer cannot reach the relay to enroll a phone")
	// ErrPairedNotRead is a pairing that worked and a list of devices that did not load.
	ErrPairedNotRead = errors.New("paired, but your devices could not be read yet; open codeaf again in a moment")
	// ErrNotJoined is an approver that has no device of its own to answer with.
	ErrNotJoined = errors.New("open codeaf on this computer once, then approve again")
)

// checkNumberMismatchError phrases a failed --check comparison in design 9.2's
// exact sentence while unwrapping to ErrCheckMismatch for callers that test the family.
type checkNumberMismatchError struct{}

func (checkNumberMismatchError) Error() string {
	return "that check number does not match. Nothing was approved."
}
func (checkNumberMismatchError) Unwrap() error { return ErrCheckMismatch }

// ErrCheckNumberMismatch is returned by ApproveClientChecked when the typed check digits do not match.
var ErrCheckNumberMismatch error = checkNumberMismatchError{}

type cannotReachError struct{ line string }

func (e cannotReachError) Error() string { return e.line }
func (e cannotReachError) Unwrap() error { return ErrCannotReach }

// NoDoorForServe gives the machine operator a remedy on this machine.
func NoDoorForServe(service string) error {
	return fmt.Errorf("the relay at %s syncs chats but does not connect machines — run your own with `codeaf relay` and set %s to it", service, RelayEnv)
}

// notConnectedError keeps readiness checks independent of the visible sentence.
type notConnectedError struct{ name string }

func (e notConnectedError) Error() string {
	return fmt.Sprintf("%s is not connected to the relay right now — run `codeaf serve` on that machine", e.name)
}
func (e notConnectedError) Unwrap() error { return ErrNotConnected }

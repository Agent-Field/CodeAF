package pair

import (
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/devname"
)

// The sentences of a pairing that are not errors, written once so that the
// terminal and the chat say the same thing in the same words. A person learns
// one pairing: the code shape, the three words and the y or n are the same on
// every screen that shows them.

// AskChoice is what a person is offered under a question: no default, so a
// stray Enter never lets a device in.
const AskChoice = "y / n"

// ExampleChatCode keeps the help on both terminal doors aligned with the code shape.
const ExampleChatCode = "04-063-213"

// AskChatsLine is the question the device that shares its chats puts to a person.
func AskChatsLine(label, words string) string {
	return `"` + label + `" wants your chats. Same three words on that screen: ` + words + `?`
}

// AskMachineLine is the question a machine puts to a person before a device may
// use it.
func AskMachineLine(label, words string) string {
	return `"` + label + `" wants to use this machine. Same three words on that screen: ` + words + `?`
}

// BurnLine is what the device that shows a code says when a wrong one was typed.
// The new code follows it without a keypress.
const BurnLine = "someone typed a wrong code. New code:"

// WaitingChatsLine is what the joining device shows while a person decides on
// the other one: the words that screen should be showing.
func WaitingChatsLine(words string) string {
	return "Waiting for approval on your other device; it should show: " + words
}

// ReplaceAskLine describes the state replacement before either surface acts.
const ReplaceAskLine = "Pair with your other devices? This computer's existing chats stay here but stop syncing; shared memories and settings are cleared; with share teams on, teams are set aside while the other devices supply theirs. Provider keys saved on this computer stay here."

// TeamsAsideLine keeps a preserved team's recovery path in the pairing receipt.
func TeamsAsideLine(path string) string {
	if path == "" {
		return ""
	}
	return "This computer's teams were set aside to " + path + "."
}

// JoinedLine is what the joining device says when it worked.
const openChatsLine = ". Run codeaf to open your chats."
const JoinedLine = "Paired with your other device" + openChatsLine

// AlreadyPairedLine is the no-change result on every pairing surface.
const AlreadyPairedLine = "already paired; nothing changed"

// FollowedLine is what the joining device says when it was on an identity that
// was rotated and has moved to the one that replaced it.
const FollowedLine = JoinedLine

// Sentence is how a finished join reads: a computer that held these chats
// already is told nothing changed, one that followed a rotation says so, and any
// other is told it has the chats now.
func (j Joined) Sentence() string {
	switch {
	case j.Already:
		return ErrAlreadyPaired.Error()
	case j.Successor:
		return PairedWithLine(j.With)
	}
	line := PairedWithLine(j.With)
	if j.TeamsAside != "" {
		line += " " + TeamsAsideLine(j.TeamsAside)
	}
	return line
}

// PairedChatsLine is what the sharing device says when it worked.
func PairedChatsLine(label string) string { return ApprovedLine(label) }

// ── joining by link ──────────────────────────────────────────────────────────

// Invite is what the new device shows while it waits.
type Invite struct {
	Ref       LinkRef
	Check     string
	ExpiresIn time.Duration
	// Via is the sync address the approving device must use when it is not the
	// default one; empty otherwise.
	Via string
}

// InviteLines is what the new device prints: who should approve, the link, the
// typed form for a terminal, the check number to compare, and the wait.
func InviteLines(in Invite) string {
	var b strings.Builder
	b.WriteString("Approve this device from one you already use.\n\n")
	link := in.Ref.URL()
	if in.Via != "" {
		link = in.Ref.URLAt(in.Via)
	}
	if link != "" {
		b.WriteString("Open this link there:\n")
		fmt.Fprintf(&b, "  %s\n\n", link)
	}
	b.WriteString("Or, on a computer with codeaf, run:\n")
	fmt.Fprintf(&b, "  %s\n\n", ApproveCommand(in.Ref, in.Via))
	fmt.Fprintf(&b, "Check number: %s \u2014 the other device shows the same number.\n", in.Check)
	fmt.Fprintf(&b, "Waiting for approval (%d minutes). Press ctrl+c to cancel.", int(in.ExpiresIn/time.Minute))
	return b.String()
}

// ApproveCommand is the typed form of an approval.
func ApproveCommand(ref LinkRef, via string) string {
	cmd := "codeaf pair approve " + ref.Token()
	if via != "" {
		cmd += " --via " + via
	}
	return cmd
}

// JoinedFleetLine is what the new device says when it is in. No workspaces
// yet says nothing about them, as a zero is never printed.
func JoinedFleetLine(workspaces int) string {
	return PairedWithLine("")
}

// platformWords are the names a person knows their system by, keyed by the
// platform a computer reports.
var platformWords = map[string]string{
	"darwin": "Mac", "linux": "Linux", "windows": "Windows",
	"ios": "iPhone or iPad", "android": "Android",
}

// ComputerLabel retains the name and adds a familiar platform when known.
func ComputerLabel(name, platform string) string {
	name = devname.Shown(name)
	if word, ok := platformWords[platform]; ok {
		return fmt.Sprintf("%s (%s)", name, word)
	}
	return name
}

// WantsToJoinLine tells the approving person which device is asking. A system
// that has no familiar name is left out rather than shown as a raw word.
func WantsToJoinLine(name, platform string) string {
	name = devname.Shown(name)
	if word, ok := platformWords[platform]; ok {
		return fmt.Sprintf("%s (%s) wants to pair.", name, word)
	}
	return fmt.Sprintf("%s wants to pair.", name)
}

// CheckQuestion is what the approving person is asked: the number must match
// the one the new device shows, in the words the app's approve screen uses.
func CheckQuestion(check string) string {
	return "Check number " + check + ". Approve only if the new device shows the same number."
}

// PairedControlLine tells the approving person that a newly paired computer can
// view and type into chats on this computer and where to change that permission.
func PairedControlLine(name string) string {
	return name + " can also see and control your chats here. Change that in /devices."
}

// ApprovedLine is what the approving device says when it let one in.
func ApprovedLine(name string) string { return name + " is now paired. " + PairedControlLine(name) }

// PhoneWantsToConnectLine is the heading when a phone asks to connect.
const PhoneWantsToConnectLine = "A phone wants to connect."

// PhoneAccessLine states what a paired phone can and cannot do across the fleet.
const PhoneAccessLine = "With Watch it can read chats, outputs, Library pages and saved allows. With Type it can start work, answer and revoke saved allows."

// PhoneCheckQuestion is what the approving person is asked when a phone connects.
func PhoneCheckQuestion(check string) string {
	return "Check number " + check + ". Approve only if the phone shows the same number."
}

// ApprovedPhoneLine is what the approving computer says when it let a phone in.
func ApprovedPhoneLine(name string) string {
	return name + " is now paired as a phone. It can start chats and answer on every computer you have paired. Remove it in /devices."
}

// RecordUnsaidLine is what a device says when its own record did not reach the
// directory after a pairing that itself worked: the pairing stands, and the
// next chat start writes the record anyway, so this is one dim line and not a
// failure.
func RecordUnsaidLine(err error) string {
	return "paired; this computer will appear on your other devices after the next chat starts"
}

// DeclinedLine is what the approving device says after a no.
const DeclinedLine = "Declined. Nothing was paired."

// CancelledLine is what a person sees after ctrl+c ends a pairing they began.
const CancelledLine = "Cancelled. Nothing was paired."

// ── naming this computer ─────────────────────────────────────────────────────

// RenamedAloneLine is what a computer with no other device says after it was
// named: the name is kept here, and there is nobody yet to show it to.
func RenamedAloneLine(name string) string {
	return fmt.Sprintf("This computer is now called %s.", name)
}

// RenamedLine is what a computer in a fleet says after it was named and the
// sync service has the new name, so every other device shows it.
func RenamedLine(name string) string {
	return fmt.Sprintf("This computer is now called %s on all your devices.", name)
}

// RenamedHereLine is what it says when the new name is kept here but the sync
// service could not be reached: the next time this computer connects it tells
// the others, so nothing needs to be typed again.
func RenamedHereLine(name string) string {
	return fmt.Sprintf("This computer is now called %s. Your other devices will show it after this one next connects.", name)
}

// NamePrompt is the question a person is asked while a computer joins: the name
// is already filled in with the host name, and Enter keeps it.
func NamePrompt(name string) string {
	return fmt.Sprintf("Your other devices will call this computer %q. Press Enter to keep that, or type another name:", name)
}

// NameTried is the sentence for a name that was refused, then the question again.
func NameTried(err error) string { return err.Error() + " \u2014 try another." }

// PlatformWord omits unknown platform values instead of inventing a reading.
func PlatformWord(platform string) string { return platformWords[platform] }

// PairedWithLine gives both joining roads the same next step.
func PairedWithLine(name string) string {
	if name == "" {
		return JoinedLine
	}
	return "Paired with " + name + openChatsLine
}

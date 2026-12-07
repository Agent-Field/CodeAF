package main

// `codeaf phone`: pair a phone in one step. This computer makes a one-time
// invite, prints it as a QR code and a link, and waits. The phone that opens
// the link is paired at once: holding the link is the permission, as when a
// messaging app links a new device. `--confirm` keeps the four check digits
// for a person who wants to compare them as well.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/Agent-Field/codeaf/internal/identity"
	"github.com/Agent-Field/codeaf/internal/pair"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
	"github.com/Agent-Field/codeaf/internal/tui3"
)

// phoneInvitePoll reads the invite's request this often. The sync service
// allows twenty reads of an unknown code a minute from one network.
const phoneInvitePoll = 3500 * time.Millisecond

type phoneInviteOptions struct {
	via      string        // the sync address, instead of this computer's configured one
	confirm  bool          // ask for the phone's four check digits before pairing
	every    time.Duration // poll interval; phoneInvitePoll when zero
	lifetime time.Duration // how long the invite lasts; pair.InviteLifetime when zero
}

const (
	phoneInviteScanLine    = "Scan this code with your iPhone camera, or open WorkAF and scan it there."
	phoneInviteSecretLine  = "This link works once, for 10 minutes. Anyone with it can pair a phone, so keep it to yourself."
	phoneInviteWaitingLine = "Waiting for your phone…"
	phoneInviteDigitsAsk   = "Type the four digits shown on the phone: "
)

func phoneRevokeLine(name string) string {
	return "To remove it: codeaf devices revoke '" + strings.ReplaceAll(name, "'", "'\\''") + "'"
}

func (d pairDoor) invitePhone(ctx context.Context, o phoneInviteOptions) error {
	if o.every <= 0 {
		o.every = phoneInvitePoll
	}
	if o.lifetime <= 0 {
		o.lifetime = pair.InviteLifetime
	}
	route, err := d.mailbox(o.via)
	if err != nil {
		return err
	}
	who, err := d.approver(route)
	if errors.Is(err, pair.ErrNotJoined) {
		// A computer meeting its first phone has no identity yet; make its own.
		if _, err = identity.EnsureSolo(d.joining(false).Home); err == nil {
			who, err = d.approver(route)
		}
	}
	if err != nil {
		return err
	}
	sync := who.SyncURL
	if strings.TrimSpace(sync) == "" {
		sync = route.URL
	}
	inv, err := pair.NewPhoneInvite(sync)
	if err != nil {
		return err
	}
	link := inv.Link()
	if code, err := qrText(link); err == nil {
		d.term.say(code)
	}
	d.term.say(phoneInviteScanLine)
	d.term.say(link)
	d.term.say(phoneInviteSecretLine)
	d.term.say(phoneInviteWaitingLine)

	waiting, stop := context.WithTimeout(ctx, o.lifetime)
	defer stop()
	asking, err := who.AwaitPhone(waiting, inv, o.every)
	if err != nil {
		return d.endedByPerson(ctx, err)
	}
	check := ""
	if o.confirm {
		d.term.stopProgress()
		fmt.Fprint(d.term.out, phoneInviteDigitsAsk)
		typed, ok := d.term.lines.next(ctx)
		if !ok {
			return d.endedByPerson(ctx, ctx.Err())
		}
		if check = strings.TrimSpace(typed); check == "" {
			check = "-"
		}
	}
	if err := d.admitPhone(ctx, route, who, asking, check); err != nil {
		return err
	}
	d.term.say(phoneRevokeLine(asking.Name))
	return nil
}

// admitPhone lets a phone in, checking typedCheck first when it is not empty,
// and records it on this computer as approvePhone always has.
func (d pairDoor) admitPhone(ctx context.Context, route pair.Mailbox, who pair.Approver, asking pair.Asking, typedCheck string) error {
	var err error
	if typedCheck != "" {
		err = who.ApproveClientChecked(ctx, asking, typedCheck)
	} else {
		err = who.ApproveClient(ctx, asking)
	}
	if err != nil {
		err = settleApproval(who, asking, err)
		if errors.Is(err, tui3.ErrAnswerNotArrived) {
			return errors.New(pairAnswerNotArrived)
		}
		if err != nil {
			return err
		}
	}
	if err := syncsetup.NotePhoneApproved(d.joining(false).Home, asking.DeviceID()); err != nil {
		return err
	}
	d.recordOwnRowOrSay(ctx, route)
	d.term.say(pair.ApprovedPhoneLine(asking.Name))
	return nil
}

// qrText draws text as a QR code in half-height blocks, two rows of the code a
// line, with explicit colours so it scans on a light or a dark terminal.
func qrText(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 2
	black := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y)
	}
	colour := func(dark bool, fg bool) int {
		switch {
		case dark && fg:
			return 30
		case dark:
			return 40
		case fg:
			return 97
		}
		return 107
	}
	var b strings.Builder
	side := code.Size + 2*quiet
	for y := 0; y < side; y += 2 {
		for x := 0; x < side; x++ {
			fmt.Fprintf(&b, "\x1b[%d;%dm▀", colour(black(x, y), true), colour(black(x, y+1), false))
		}
		b.WriteString("\x1b[0m")
		if y+2 < side {
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

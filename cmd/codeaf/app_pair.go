package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/devname"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/identity"
	"github.com/Agent-Field/codeaf/internal/pair"
	"github.com/Agent-Field/codeaf/internal/syncsetup"
	"github.com/Agent-Field/codeaf/internal/tui3"
)

const appJoinBusy = "Finish the work on this computer before joining another computer."
const appJoining = "Pairing is joining another computer. Finish pairing and restart codeaf before starting work."

type appPair struct {
	last    *appPairOperation
	mu      sync.Mutex
	next    uint64
	current *appPairOperation
	restart bool
}
type appPairOperation struct {
	backend  *appBackend
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	answer   chan string
	view     appwire.Pairing
	question uint64
	joining  bool
	finished bool
}

func pairSnapshot(p appwire.Pairing) appwire.Pairing {
	p.Lines = slices.Clone(p.Lines)
	if p.Question != nil {
		q := *p.Question
		q.Options = slices.Clone(q.Options)
		p.Question = &q
	}
	if p.Error != nil {
		e := *p.Error
		p.Error = &e
	}
	return p
}
func (*appBackend) PairingAvailable() bool { return cell.Available() }

func (b *appBackend) StartPair(p appwire.PairStartParams) (appwire.Pairing, error) {
	switch p.Mode {
	case "offer_code", "request_link":
	case "use_code":
		if strings.TrimSpace(p.Code) == "" {
			return appwire.Pairing{}, appwire.Errorf(appwire.CodeBadParams, "code is required")
		}
	case "approve_link":
		if strings.TrimSpace(p.Link) == "" {
			return appwire.Pairing{}, appwire.Errorf(appwire.CodeBadParams, "link is required")
		}
	default:
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeBadParams, "unknown pairing mode")
	}
	if p.Name != "" {
		if _, err := devname.Clean(p.Name); err != nil {
			return appwire.Pairing{}, appwire.Errorf(appwire.CodeBadParams, "%s", err)
		}
	}
	b.pair.mu.Lock()
	defer b.pair.mu.Unlock()
	if b.pair.current != nil && !b.pair.current.finished {
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeBusy, "Another pairing is running on this computer.")
	}
	if b.pair.restart {
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeBusy, "Restart codeaf to finish joining this computer.")
	}
	joining := p.Mode == "use_code" || p.Mode == "request_link"
	busy, closed := false, false
	b.locked(func() {
		closed = b.closing
		if joining {
			for _, a := range b.agents {
				if a.opening || a.starting || a.view.State == appwire.StateWorking || a.view.State == appwire.StateNeedsYou || a.live != nil && (a.live.running || a.live.needsYou()) {
					busy = true
					break
				}
			}
		}
	})
	if closed {
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeClosed, "codeaf is shutting down")
	}
	if busy {
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeBusy, appJoinBusy)
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.pair.next++
	op := &appPairOperation{backend: b, ctx: ctx, cancel: cancel, done: make(chan struct{}), answer: make(chan string, 1), joining: joining,
		view: appwire.Pairing{ID: fmt.Sprintf("pair-%d", b.pair.next), Mode: p.Mode, State: "preparing", Lines: []string{}}}
	b.pair.current = op
	op.emitLocked()
	guard.Go("app/pair", func() { defer close(op.done); defer cancel(); op.run(p) })
	return pairSnapshot(op.view), nil
}

// The previous finished operation remains addressable while the next runs.
func (b *appBackend) pairOperationLocked(id string) *appPairOperation {
	if op := b.pair.current; op != nil && (id == "" || op.view.ID == id) {
		return op
	}
	if op := b.pair.last; op != nil && (id == "" || op.view.ID == id) {
		return op
	}
	return nil
}

func (b *appBackend) GetPair(id string) (*appwire.Pairing, error) {
	b.pair.mu.Lock()
	defer b.pair.mu.Unlock()
	op := b.pairOperationLocked(id)
	if op == nil && id == "" {
		return nil, nil
	}
	if op == nil || id != "" && op.view.ID != id {
		return nil, appwire.Errorf(appwire.CodeNotFound, "that pairing is not here")
	}
	p := pairSnapshot(op.view)
	return &p, nil
}
func (b *appBackend) AnswerPair(p appwire.PairAnswerParams) (appwire.Pairing, error) {
	b.pair.mu.Lock()
	defer b.pair.mu.Unlock()
	op := b.pairOperationLocked(p.ID)
	if op == nil || op.view.ID != p.ID {
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeNotFound, "that pairing is not here")
	}
	q := op.view.Question
	if op.finished || q == nil || q.ID != p.Question || !slices.ContainsFunc(q.Options, func(o appwire.PairOption) bool { return o.ID == p.Option }) {
		return appwire.Pairing{}, appwire.Errorf(appwire.CodeBadParams, "that answer is not waiting")
	}
	op.view.Question, op.view.State = nil, "waiting"
	op.emitLocked()
	op.answer <- p.Option
	return pairSnapshot(op.view), nil
}
func (b *appBackend) CancelPair(id string) (appwire.Pairing, error) {
	cancelPair := func() (*appPairOperation, error) {
		b.pair.mu.Lock()
		defer b.pair.mu.Unlock()
		op := b.pairOperationLocked(id)
		if op == nil || op.view.ID != id {
			return nil, appwire.Errorf(appwire.CodeNotFound, "that pairing is not here")
		}
		op.cancel()
		return op, nil
	}
	op, err := cancelPair()
	if err != nil {
		return appwire.Pairing{}, err
	}
	<-op.done
	b.pair.mu.Lock()
	defer b.pair.mu.Unlock()
	return pairSnapshot(op.view), nil
}
func (b *appBackend) closePair() {
	cancelCurrent := func() *appPairOperation {
		b.pair.mu.Lock()
		defer b.pair.mu.Unlock()
		op := b.pair.current
		if op != nil {
			op.cancel()
		}
		return op
	}
	op := cancelCurrent()
	if op != nil {
		<-op.done
	}
}
func (b *appBackend) pairingWorkRefusal() error {
	b.pair.mu.Lock()
	defer b.pair.mu.Unlock()
	if b.pair.restart || b.pair.current != nil && b.pair.current.joining && !b.pair.current.finished {
		return appwire.Errorf(appwire.CodeBusy, appJoining)
	}
	return nil
}
func (o *appPairOperation) emitLocked() {
	o.backend.emit.Emit(appwire.EventPairChanged, appwire.PairResult{Pairing: pairSnapshot(o.view)})
}
func (o *appPairOperation) update(fn func(*appwire.Pairing)) {
	o.backend.pair.mu.Lock()
	defer o.backend.pair.mu.Unlock()
	if o.finished {
		return
	}
	fn(&o.view)
	o.emitLocked()
}
func (o *appPairOperation) line(line string) {
	o.update(func(p *appwire.Pairing) { p.Lines = append(p.Lines, strings.Split(line, "\n")...) })
}
func (o *appPairOperation) ask(ctx context.Context, kind, title, detail string, options []appwire.PairOption) string {
	o.update(func(p *appwire.Pairing) {
		o.question++
		p.State = "question"
		p.Question = &appwire.PairQuestion{ID: fmt.Sprint(o.question), Kind: kind, Title: title, Detail: detail, Options: options}
	})
	select {
	case a := <-o.answer:
		return a
	case <-ctx.Done():
		return ""
	case <-o.ctx.Done():
		return ""
	}
}
func (o *appPairOperation) finish(state, line string, failure *appwire.PairError, restart bool) {
	o.backend.pair.mu.Lock()
	defer o.backend.pair.mu.Unlock()
	if o.finished {
		return
	}
	o.finished = true
	o.backend.pair.last = o
	o.view.State = state
	o.view.Question = nil
	o.view.Code = ""
	o.view.Link = ""
	o.view.Words = ""
	o.view.ExpiresAt = time.Time{}
	if line != "" {
		o.view.Lines = append(o.view.Lines, strings.Split(line, "\n")...)
	}
	if failure != nil {
		e := *failure
		o.view.Error = &e
	}
	o.view.Restart = restart
	o.backend.pair.restart = restart
	o.emitLocked()
}
func (o *appPairOperation) run(p appwire.PairStartParams) {
	err, restart := o.perform(p)
	if err != nil && p.Mode == "offer_code" && !identity.Solo(o.backend.relayHome()) {
		// The identity left after a yes even though the pairing did not finish
		// here (not confirmed, a lost answer, a cancel while it was being
		// read), so this computer syncs from now on, and says so.
		o.announceSync()
	}
	switch {
	case err == nil:
		if !restart {
			guard.Go("app/paired-chats", func() { _, _ = o.backend.ListChats() })
		}
		// These events precede done: a desktop may immediately restart on done.
		o.announceSync()
		o.finish("done", "", nil, restart)
	case errors.Is(err, pair.ErrNotConfirmed):
		// A cancel after the answer went out lands here too: the other
		// computer may hold the chats, so this is never "Nothing was paired".
		o.finish("failed", "", appPairError(err), false)
	case o.ctx.Err() != nil || errors.Is(err, context.Canceled):
		o.finish("cancelled", appPairCancelled, nil, false)
	case errors.Is(err, pair.ErrRefused):
		o.finish("cancelled", appPairDeclined, nil, false)
	default:
		// The failure sentence is the error alone; repeating it as a line showed it twice.
		o.finish("failed", "", appPairError(err), false)
	}
}

// announceSync wakes this computer's device and chat publication and tells the
// app its devices and sync now, because the pairing changed whether it syncs.
func (o *appPairOperation) announceSync() {
	o.backend.devices.wakePublication()
	o.backend.chats.wakePublication()
	o.backend.publishDevices()
	o.backend.startPhoneRunner()
	if r := o.backend.clientRunner.Load(); r != nil {
		r.Changed()
	}
	sync, _ := o.backend.SyncStatus()
	o.backend.emit.Emit(appwire.EventSyncChanged, appwire.SyncChanged{Sync: sync})
}
func (b *appBackend) waitStartupReady(ctx context.Context) error {
	if b.startupDone == nil {
		return nil
	}
	select {
	case <-b.startupDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (o *appPairOperation) perform(p appwire.PairStartParams) (error, bool) {
	dir := o.backend.relayHome()
	if reason := cell.UnavailableReason(); reason != "" {
		return errors.New(reason), false
	}
	if o.joining {
		// Wait for asynchronous startup initialization (crews sweep and
		// automations store open) so a freshly reopened home never refuses a
		// pairing code while startup is still finishing on disk.
		if err := o.backend.waitStartupReady(o.ctx); err != nil {
			return err, false
		}
	}
	if p.Name != "" && !o.joining {
		if _, err := devname.Set(dir, p.Name); err != nil {
			return err, false
		}
	}
	via := ""
	if p.Mode == "approve_link" {
		via = pair.LinkRelay(p.Link)
	}
	route, err := pairMailboxAt(dir, via)
	if err != nil {
		return err, false
	}
	record := func() {
		if p.Name != "" && o.joining {
			_, _ = devname.Set(dir, p.Name)
		}
		_ = ownDeviceRecord(o.ctx, dir, route)
		notePaired(dir, route)
		// JoinByLink already samples through its fleet read after installing.
		if p.Mode != "request_link" {
			samplePairedStorage(o.ctx, dir, route)
		}
	}
	// recordPhone is what approving a PHONE does: this computer's own record, and nothing
	// that says another computer is paired or samples the shared storage, because a
	// phone is not another computer of this identity (contract P13).
	recordPhone := func() {
		_ = ownDeviceRecord(o.ctx, dir, route)
	}
	switch p.Mode {
	case "offer_code":
		grant, err := pairGrantAt(dir, route)
		if err != nil {
			return err, false
		}
		name, err := pair.Offer(o.ctx, route, grant, o)
		if err != nil {
			return err, false
		}
		record()
		o.line(appPairPaired(name))
		return nil, false
	case "use_code":
		// A typo is refused before the directory is asked anything.
		if _, err := pair.ReadJoinCode(p.Code); err != nil {
			return err, false
		}
		joining := pairJoiningAt(dir)(false)
		// What this computer already holds is refused before the other one is
		// asked to approve, as the terminal does. A directory that cannot be read
		// leaves refusals to after the approval, where the other computer still
		// never says it paired one that refused.
		standing, _ := joinStanding(o.ctx, dir, func() (pair.Mailbox, error) { return route, nil })
		if err := standing.refusal(); err != nil {
			return err, false
		}
		joining.Revoked, joining.Alone = standing.revoked, standing.alone()
		if p.Name != "" {
			joining.Label = p.Name
		}
		joined, err := pair.Join(o.ctx, route, joining, p.Code, o)
		if err != nil {
			return err, false
		}
		if !joined.Already {
			record()
		}
		o.line(appPairJoinedLine(joined))
		return nil, !joined.Already
	case "request_link":
		joining := linkJoining(dir)(route, false)
		standing, _ := joinStanding(o.ctx, dir, func() (pair.Mailbox, error) { return route, nil })
		if err := standing.refusal(); err != nil {
			return err, false
		}
		joining.Revoked = standing.revoked
		if p.Name != "" {
			joining.Label = p.Name
		}
		joined, err := pair.JoinByLink(o.ctx, linkRequests(route), joining, o)
		if err != nil && !errors.Is(err, pair.ErrPairedNotRead) {
			return err, false
		}
		if !joined.Already {
			record()
		}
		if err != nil {
			o.line(appPairListUnread)
		} else {
			o.line(appPairJoinedLine(joined.Joined))
		}
		return nil, !joined.Already
	case "approve_link":
		ref, err := pair.ReadLink(p.Link)
		if err != nil {
			return err, false
		}
		who, err := appLinkApprover(dir)(route)
		if err != nil {
			return err, false
		}
		who.BeforeApprove = func(ctx context.Context) error {
			_ = ownDeviceRecord(ctx, dir, route)
			return nil
		}
		asking, err := who.Look(o.ctx, ref)
		if errors.Is(err, pair.ErrLinkDecided) {
			if outcome, devID, isClient := approvedDeviceHere(who, ref.Code, ""); outcome == requestApprovedHere {
				// An approval whose reply was lost: a computer shares the identity,
				// while a phone opens only the phone gate (contract P13).
				if isClient {
					if err := syncsetup.NotePhoneApproved(dir, devID); err != nil {
						return err, false
					}
				} else if err := pair.EndSoloAt(dir, pair.Permits()); err != nil {
					return err, false
				}
				if isClient {
					recordPhone()
				} else {
					record()
				}
				o.line(tui3.ErrAlreadyPaired.Error())
				return nil, false
			}
		}
		if err != nil {
			return err, false
		}
		if asking.Client {
			o.line(pair.PhoneWantsToConnectLine)
			answer := o.ask(o.ctx, "approve", pair.PhoneWantsToConnectLine, pair.PhoneCheckQuestion(asking.Check), pairApprovalOptions())
			if answer != "y" {
				if o.ctx.Err() != nil {
					return o.ctx.Err(), false
				}
				if err := who.Deny(o.ctx, asking); err != nil {
					return err, false
				}
				return pair.ErrRefused, false
			}
			if err := who.Approve(o.ctx, asking); err != nil {
				if err = settleApproval(who, asking, err); err != nil {
					return err, false
				}
			}
			if err := syncsetup.NotePhoneApproved(dir, asking.DeviceID()); err != nil {
				return err, false
			}
			recordPhone()
			o.line(pair.ApprovedPhoneLine(asking.Name))
			return nil, false
		}
		label := pair.ComputerLabel(asking.Name, asking.Platform)
		o.line(appPairApproveTitle(label))
		answer := o.ask(o.ctx, "approve", appPairApproveTitle(label), appPairCheck(label, asking.Check), pairApprovalOptions())
		if answer != "y" {
			if o.ctx.Err() != nil {
				return o.ctx.Err(), false
			}
			if err := who.Deny(o.ctx, asking); err != nil {
				return err, false
			}
			return pair.ErrRefused, false
		}
		if err := who.Approve(o.ctx, asking); err != nil {
			if err = settleApproval(who, asking, err); err != nil {
				return err, false
			}
		}
		if err := pair.EndSoloAt(dir, pair.Permits()); err != nil {
			return err, false
		}
		record()
		o.line(appPairPaired(asking.Name))
		return nil, false
	}
	return errors.New("unknown pairing mode"), false
}

// appLinkApprover is this computer as the device that approves a link from the app.
var appLinkApprover = linkApprover

func (o *appPairOperation) Show(code *pair.Code, lines string) {
	o.update(func(p *appwire.Pairing) {
		p.State = "waiting"
		p.Code = code.Shown()
		p.ExpiresAt = code.Born().Add(pair.CodeValidFor)
		p.Lines = append(p.Lines, appPairCodeLines(code.Shown())...)
	})
}
func (o *appPairOperation) Burned() { o.line(appPairBurned) }
func (o *appPairOperation) Ask(ctx context.Context, label, words string) bool {
	o.update(func(p *appwire.Pairing) { p.Words = words })
	return o.ask(ctx, "approve", appPairApproveTitle(label), appPairWords(label, words), pairApprovalOptions()) == "y"
}
func (o *appPairOperation) Waiting(words string) {
	o.update(func(p *appwire.Pairing) {
		p.State = "waiting"
		p.Words = words
		p.Lines = append(p.Lines, appPairWaiting(words))
	})
}
func (o *appPairOperation) Invited(in pair.Invite) {
	o.update(func(p *appwire.Pairing) {
		p.State = "waiting"
		p.Link = in.Ref.URL()
		if in.Via != "" {
			p.Link = in.Ref.URLAt(in.Via)
		}
		p.Words = in.Check
		p.ExpiresAt = time.Now().Add(in.ExpiresIn)
		p.Lines = append(p.Lines, appPairInviteLines(in.Check, in.ExpiresIn)...)
	})
}

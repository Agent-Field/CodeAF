package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/home"
)

var _ appwire.InviteInbox = (*appBackend)(nil)

// appInviteInboxFile keeps the invite links that reached this computer, in
// the engine home beside its other private state (0600: a link is its secret).
const appInviteInboxFile = "invite_inbox.json"

// appInviteCaller is the caller an inbox check goes as: it only reads.
const appInviteCaller = "invite-inbox"

type appInviteRow struct {
	Link    string    `json:"link"`
	AddedAt time.Time `json:"added_at"`
}

var appInviteInboxMu sync.Mutex

func appInviteInboxPath() string {
	return home.Join(appInviteInboxFile)
}

func appReadInviteInbox() []appInviteRow {
	var rows []appInviteRow
	if data, err := os.ReadFile(appInviteInboxPath()); err == nil {
		_ = json.Unmarshal(data, &rows)
	}
	return rows
}

func appWriteInviteInbox(rows []appInviteRow) error {
	path := appInviteInboxPath()
	if len(rows) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// InviteInboxAdd keeps link (newest first, at most MaxInviteInbox) and
// answers the factory's word on it now.
func (b *appBackend) InviteInboxAdd(ctx context.Context, link string) (appwire.InviteInboxRow, error) {
	access, err := b.FactoryAccessCheck(ctx, appInviteCaller, link)
	if err != nil {
		return appwire.InviteInboxRow{}, err
	}
	now := time.Now().UTC()
	appInviteInboxMu.Lock()
	defer appInviteInboxMu.Unlock()
	rows := slices.DeleteFunc(appReadInviteInbox(), func(r appInviteRow) bool { return r.Link == link })
	rows = append([]appInviteRow{{Link: link, AddedAt: now}}, rows...)
	if len(rows) > appwire.MaxInviteInbox {
		rows = rows[:appwire.MaxInviteInbox]
	}
	if err := appWriteInviteInbox(rows); err != nil {
		return appwire.InviteInboxRow{}, appEngineError(err)
	}
	return appwire.InviteInboxRow{Link: link, AddedAt: now, Access: access}, nil
}

// appInviteInboxRows reads the kept links under the inbox lock. The lock is
// released from a defer so a panic a guard absorbs cannot leave it held.
func appInviteInboxRows() []appInviteRow {
	appInviteInboxMu.Lock()
	defer appInviteInboxMu.Unlock()
	return appReadInviteInbox()
}

// InviteInboxList checks every kept link afresh.
func (b *appBackend) InviteInboxList(ctx context.Context) (appwire.InviteInboxResult, error) {
	rows := appInviteInboxRows()
	out := appwire.InviteInboxResult{Invites: make([]appwire.InviteInboxRow, 0, len(rows))}
	for _, r := range rows {
		access, err := b.FactoryAccessCheck(ctx, appInviteCaller, r.Link)
		if err != nil {
			access = appwire.FactoryAccess{State: "unreachable", Message: "This invite could not be checked."}
		}
		if access.State == "ready" {
			out.Open++
		}
		out.Invites = append(out.Invites, appwire.InviteInboxRow{Link: r.Link, AddedAt: r.AddedAt, Access: access})
	}
	return out, nil
}

// InviteInboxRemove forgets link here; the factory is not told.
func (b *appBackend) InviteInboxRemove(link string) error {
	appInviteInboxMu.Lock()
	defer appInviteInboxMu.Unlock()
	rows := appReadInviteInbox()
	kept := slices.DeleteFunc(slices.Clone(rows), func(r appInviteRow) bool { return r.Link == link })
	if len(kept) == len(rows) {
		return nil
	}
	if err := appWriteInviteInbox(kept); err != nil {
		return appEngineError(err)
	}
	return nil
}

// FactoryAccessDecline sends the factory the person's no and drops the link.
func (b *appBackend) FactoryAccessDecline(ctx context.Context, caller, link string) (appwire.FactoryAccess, error) {
	out, err := b.factoryHub().access(ctx, caller, link, "decline")
	if err != nil {
		return out, err
	}
	_ = b.InviteInboxRemove(link)
	return out, nil
}

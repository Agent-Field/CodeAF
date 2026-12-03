package appwire

import (
	"context"
	"time"
)

// ── INVITES THAT REACHED THIS COMPUTER ─────────────────────────────────────
//
// No directory says which organizations have invited a person, and none
// should: an organization's existence and its invites are its own. What the
// engine can know honestly is the invite links that reached this computer — a
// deep link opened, a link pasted — and what each factory says of them now.
// The desk adds a link when one arrives; invites.inbox answers each with a
// fresh check, so a badge counts only invites still open. Declining sends the
// factory the person's no (factory.access_decline) and drops the row.

// FeatureInvitesInbox names invites.inbox, invites.inbox_add,
// invites.inbox_remove and factory.access_decline.
const FeatureInvitesInbox = "invites.inbox"

// InviteInboxRow is one received link and the factory's word on it now.
type InviteInboxRow struct {
	Link    string        `json:"link"`
	AddedAt time.Time     `json:"added_at"`
	Access  FactoryAccess `json:"access"`
}

// InviteInboxResult is the inbox, newest first; Open counts rows whose
// access state is ready.
type InviteInboxResult struct {
	Invites []InviteInboxRow `json:"invites"`
	Open    int              `json:"open"`
}

// InviteInbox is the engine's half.
type InviteInbox interface {
	InviteInboxAdd(ctx context.Context, link string) (InviteInboxRow, error)
	InviteInboxList(ctx context.Context) (InviteInboxResult, error)
	InviteInboxRemove(link string) error
	FactoryAccessDecline(ctx context.Context, caller, link string) (FactoryAccess, error)
}

type inviteInboxLinkParams struct {
	Link string `json:"link"`
}

// MaxInviteInbox bounds the rows kept.
const MaxInviteInbox = 20

func inviteInboxOf(e Engine) (InviteInbox, error) {
	i, ok := e.(InviteInbox)
	if !ok {
		return nil, Errorf(CodeUnknownMethod, "this engine keeps no invite inbox")
	}
	return i, nil
}

func init() {
	methods["invites.inbox_add"] = typed(func(e Engine, p inviteInboxLinkParams) (*InviteInboxRow, error) {
		i, err := inviteInboxOf(e)
		if err != nil {
			return nil, err
		}
		link, err := factoryLink(p.Link)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		row, err := i.InviteInboxAdd(ctx, link)
		if err != nil {
			return nil, err
		}
		return &row, nil
	})
	methods["invites.inbox"] = typed(func(e Engine, _ struct{}) (*InviteInboxResult, error) {
		i, err := inviteInboxOf(e)
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := i.InviteInboxList(ctx)
		if err != nil {
			return nil, err
		}
		if out.Invites == nil {
			out.Invites = []InviteInboxRow{}
		}
		return &out, nil
	})
	methods["invites.inbox_remove"] = typed(func(e Engine, p inviteInboxLinkParams) (*struct{}, error) {
		i, err := inviteInboxOf(e)
		if err != nil {
			return nil, err
		}
		link, err := factoryLink(p.Link)
		if err != nil {
			return nil, err
		}
		return &struct{}{}, i.InviteInboxRemove(link)
	})
	methods["factory.access_decline"] = factoryAccess("factory.access_decline", func(f Factory, ctx context.Context, caller, link string) (FactoryAccess, error) {
		i, ok := f.(InviteInbox)
		if !ok {
			return FactoryAccess{}, Errorf(CodeUnknownMethod, "this engine cannot decline an invite")
		}
		return i.FactoryAccessDecline(ctx, caller, link)
	})
}

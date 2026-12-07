package pair

// A computer inviting a phone: `codeaf phone` makes a one-time invite, shows it
// as a QR code and a link, and waits. The phone that opens the link asks under
// the invite's code and seals its keys with the invite's key, so holding the
// link is what lets it in; no digits are compared and nobody approves twice.
//
//	workaf://pair?v=1&sync=<percent-encoded address>&code=<10 characters>#<key>
//
// The key rides in the fragment and never reaches the sync service. The code is
// what the phone opens its request under, so this computer can read it without
// being told. An invite is good for one phone and ends with the command.

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/directory"
)

const invitePrefix = "workaf://pair?"

// InviteLifetime is how long `codeaf phone` waits for the phone, the same ten
// minutes a pairing request lives at the sync service.
const InviteLifetime = directory.RequestTTL

// PhoneInvite is one invitation for one phone.
type PhoneInvite struct {
	Sync string // the sync address the phone reaches this computer through
	Code string // the request code the phone opens
	Key  []byte // the one-time secret; never sent to the sync service
}

// NewPhoneInvite makes a fresh invite through sync.
func NewPhoneInvite(sync string) (PhoneInvite, error) {
	code, err := directory.NewClientCode()
	if err != nil {
		return PhoneInvite{}, err
	}
	key, err := NewLinkKey()
	if err != nil {
		return PhoneInvite{}, err
	}
	return PhoneInvite{Sync: strings.TrimRight(strings.TrimSpace(sync), "/"), Code: code, Key: key}, nil
}

// Link is the invite as the phone opens it.
func (i PhoneInvite) Link() string {
	return invitePrefix + "v=1&sync=" + url.QueryEscape(i.Sync) + "&code=" + i.Code + "#" + b64u.EncodeToString(i.Key)
}

// Ref is the request this invite names, with the key that checks it.
func (i PhoneInvite) Ref() LinkRef { return LinkRef{Code: i.Code, Key: i.Key} }

// ParsePhoneInvite reads a link made by Link, refusing any other shape.
func ParsePhoneInvite(text string) (PhoneInvite, error) {
	raw := strings.TrimSpace(text)
	query, frag, ok := strings.Cut(strings.TrimPrefix(raw, invitePrefix), "#")
	if !strings.HasPrefix(raw, invitePrefix) || !ok {
		return PhoneInvite{}, ErrInviteShape
	}
	values, err := url.ParseQuery(query)
	if err != nil || len(values) != 3 || len(values["v"]) != 1 || len(values["sync"]) != 1 || len(values["code"]) != 1 ||
		values.Get("v") != "1" {
		return PhoneInvite{}, ErrInviteShape
	}
	sync, err := ParseSetupLink(SetupLink(values.Get("sync")))
	code := values.Get("code")
	key, keyErr := b64u.DecodeString(frag)
	if err != nil || values.Get("sync") != sync || !clientCodeShape.MatchString(code) ||
		keyErr != nil || len(key) != linkKeySize || b64u.EncodeToString(key) != frag {
		return PhoneInvite{}, ErrInviteShape
	}
	return PhoneInvite{Sync: sync, Code: code, Key: key}, nil
}

// AwaitPhone reads the invite's request every interval until a phone has
// opened it, and answers who is asking. A request whose keys are not sealed
// with the invite's key is ErrInviteMisused: someone saw the code but not the
// link, and the invite is spent. The end of ctx's deadline is ErrInviteExpired.
func (a Approver) AwaitPhone(ctx context.Context, inv PhoneInvite, every time.Duration) (Asking, error) {
	for {
		r, err := a.Requests.GetRequest(ctx, inv.Code, 0)
		switch {
		case err == nil && r.State != directory.RequestPending:
			return Asking{}, ErrLinkDecided
		case err == nil:
			as, err := askingOf(inv.Ref(), r)
			if err != nil || !as.Client {
				return Asking{}, ErrInviteMisused
			}
			return as, nil
		}
		// Not asked yet, a busy sync service or a dropped connection: wait and read again.
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return Asking{}, ErrInviteExpired
			}
			return Asking{}, ctx.Err()
		case <-t.C:
		}
	}
}

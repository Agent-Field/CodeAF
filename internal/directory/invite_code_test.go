package directory

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/clientproto"
)

func inviteRequest(code string) NewRequest {
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	return NewRequest{
		Pubkey: key, X25519: key, Platform: "ios",
		NameSealed: base64.RawURLEncoding.EncodeToString(make([]byte, sealedExtra+4)),
		Class:      clientproto.ClientLinkClass,
		Bind:       base64.RawURLEncoding.EncodeToString(make([]byte, clientproto.ClientLinkBindLen)),
		Code:       code,
	}
}

// ONB: a phone that scanned a computer's invite opens its request under the
// code the invite names, so the computer can find it without being told.
func TestONBClientRequestKeepsTheInviteCode(t *testing.T) {
	links := NewLinks(time.Now, DefaultLinkLimits)
	code, err := NewClientCode()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := links.Open("phone", inviteRequest(code))
	if err != nil {
		t.Fatalf("open with invite code: %v", err)
	}
	if opened.Code != code {
		t.Fatalf("opened code = %q, want the invite's %q", opened.Code, code)
	}
	if _, err := links.Read(t.Context(), "computer", code, 0); err != nil {
		t.Fatalf("computer read of the invite code: %v", err)
	}
	// One invite, one request: a second phone with the same link is refused.
	if _, err := links.Open("other", inviteRequest(code)); !errors.Is(err, ErrExists) {
		t.Fatalf("second open of the same invite code = %v, want ErrExists", err)
	}
}

func TestONBInviteCodeShapeAndClassAreChecked(t *testing.T) {
	links := NewLinks(time.Now, DefaultLinkLimits)
	for _, code := range []string{"short", "ABCDEFGHIJ!", "iiiiiiiiii", "0123456789a"} {
		if _, err := links.Open("phone", inviteRequest(code)); !errors.Is(err, ErrBadRequest) {
			t.Fatalf("open with code %q = %v, want ErrBadRequest", code, err)
		}
	}
	computer := inviteRequest("0123456789")
	computer.Class, computer.Bind = "", ""
	if _, err := links.Open("laptop", computer); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("computer request naming a code = %v, want ErrBadRequest", err)
	}
}

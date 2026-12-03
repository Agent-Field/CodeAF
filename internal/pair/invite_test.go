package pair

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/box"

	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
)

// ONB: the link `codeaf phone` shows carries the sync address, the request code
// the phone must open, and the one-time key, which rides in the fragment.
func TestONBPhoneInviteLinkRoundTrip(t *testing.T) {
	inv, err := NewPhoneInvite("https://spark.example.ts.net:8443/")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Sync != "https://spark.example.ts.net:8443" || !clientCodeShape.MatchString(inv.Code) ||
		len(inv.Key) != clientproto.ClientLinkKeyBytes {
		t.Fatalf("invite = %+v", inv)
	}
	link := inv.Link()
	want := "workaf://pair?v=1&sync=https%3A%2F%2Fspark.example.ts.net%3A8443&code=" + inv.Code + "#" + b64u.EncodeToString(inv.Key)
	if link != want {
		t.Fatalf("link = %q, want %q", link, want)
	}
	back, err := ParsePhoneInvite(link)
	if err != nil || back.Sync != inv.Sync || back.Code != inv.Code || string(back.Key) != string(inv.Key) {
		t.Fatalf("ParsePhoneInvite = %+v, %v", back, err)
	}
	other, _ := NewPhoneInvite("https://spark.example.ts.net:8443")
	if other.Code == inv.Code || string(other.Key) == string(inv.Key) {
		t.Fatal("two invites share a code or a key")
	}
	for _, bad := range []string{
		strings.Split(link, "#")[0],                    // no key
		strings.Replace(link, "code=", "code=x", 1),    // bad code
		strings.Replace(link, "v=1", "v=2", 1),         // unknown version
		strings.Replace(link, "https%3A", "ftp%3A", 1), // not a web address
		"workaf://setup?v=1&sync=https%3A%2F%2Fa.b",
	} {
		if _, err := ParsePhoneInvite(bad); !errors.Is(err, ErrInviteShape) {
			t.Fatalf("ParsePhoneInvite(%q) = %v, want ErrInviteShape", bad, err)
		}
	}
}

// openInviteRequest is the phone that scanned inv, sealing its keys with key.
func (r *clientPairRig) openInviteRequest(t *testing.T, code string, key []byte, name string) ed25519.PublicKey {
	t.Helper()
	signPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	boxPub, _, err := box.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sealedName, err := SealDeviceName(key, name)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := r.approver.Requests.CreateRequest(context.Background(), directory.NewRequest{
		Pubkey: b64u.EncodeToString(signPub), X25519: b64u.EncodeToString(boxPub[:]),
		NameSealed: sealedName, Platform: "ios", Class: clientproto.ClientLinkClass,
		Bind: b64u.EncodeToString(clientproto.Bind(clientproto.BindMAC(key, signPub, boxPub[:]))),
		Code: code,
	})
	if err != nil || opened.Code != code {
		t.Fatalf("open invite request: %+v, %v", opened, err)
	}
	return signPub
}

type awaited struct {
	as  Asking
	err error
}

func awaitInBackground(r *clientPairRig, ctx context.Context, inv PhoneInvite) chan awaited {
	got := make(chan awaited, 1)
	go func() {
		as, err := r.approver.AwaitPhone(ctx, inv, 5*time.Millisecond)
		got <- awaited{as, err}
	}()
	return got
}

func TestONBAwaitPhoneAdmitsTheInviteHolderWithoutDigits(t *testing.T) {
	r := newClientPairRig(t)
	inv, err := NewPhoneInvite(r.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	got := awaitInBackground(r, t.Context(), inv)
	time.Sleep(30 * time.Millisecond) // the computer is already waiting when the phone scans
	signPub := r.openInviteRequest(t, inv.Code, inv.Key, "iPhone")
	res := <-got
	if res.err != nil || !res.as.Client || res.as.Name != "iPhone" {
		t.Fatalf("AwaitPhone = %+v, %v", res.as, res.err)
	}
	if err := r.approver.ApproveClient(t.Context(), res.as); err != nil {
		t.Fatalf("ApproveClient: %v", err)
	}
	decided, err := r.approver.Requests.GetRequest(t.Context(), inv.Code, 0)
	if err != nil || decided.State != directory.RequestApproved || decided.Grant == nil {
		t.Fatalf("decided = %+v, %v", decided, err)
	}
	raw, _ := b64u.DecodeString(*decided.Grant)
	grant, err := clientproto.OpenGrant(raw, inv.Key)
	if err != nil || grant.Check(clientproto.DeviceIDOf(signPub), inv.Code, signPub) != nil {
		t.Fatalf("grant under the invite key: %v", err)
	}
}

func TestONBAwaitPhoneRefusesARequestWithoutTheInviteKey(t *testing.T) {
	r := newClientPairRig(t)
	inv, _ := NewPhoneInvite(r.srv.URL)
	r.resetRecorded()
	got := awaitInBackground(r, t.Context(), inv)
	wrong, _ := NewLinkKey()
	r.openInviteRequest(t, inv.Code, wrong, "intruder")
	if res := <-got; !errors.Is(res.err, ErrInviteMisused) {
		t.Fatalf("AwaitPhone with a keyless squatter = %+v, %v, want ErrInviteMisused", res.as, res.err)
	}
	if w := r.writeRequests(); len(w) != 1 || w[0].Path != directory.LinkPath+"/requests" {
		t.Fatalf("a refused invite wrote %v", w)
	}
}

func TestONBAwaitPhoneEndsWhenTheInviteExpires(t *testing.T) {
	r := newClientPairRig(t)
	inv, _ := NewPhoneInvite(r.srv.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if res := <-awaitInBackground(r, ctx, inv); !errors.Is(res.err, ErrInviteExpired) {
		t.Fatalf("AwaitPhone past its deadline = %v, want ErrInviteExpired", res.err)
	}
}

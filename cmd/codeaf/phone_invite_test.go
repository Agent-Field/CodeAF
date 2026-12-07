package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/box"

	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/pair"
)

// scanInvite is the phone: it opens the invite link and asks under its code,
// sealing its keys with the link's key. It answers the check digits it would show.
func scanInvite(t *testing.T, link, name string) (pair.PhoneInvite, ed25519.PublicKey, string) {
	t.Helper()
	inv, err := pair.ParsePhoneInvite(link)
	if err != nil {
		t.Fatalf("the printed link is not an invite: %v", err)
	}
	signPub, _, _ := ed25519.GenerateKey(rand.Reader)
	boxPub, _, _ := box.GenerateKey(rand.Reader)
	sealed, err := pair.SealDeviceName(inv.Key, name)
	if err != nil {
		t.Fatal(err)
	}
	mac := clientproto.BindMAC(inv.Key, signPub, boxPub[:])
	b64 := base64.RawURLEncoding
	opened, err := directory.NewLinkHTTP(inv.Sync, http.DefaultClient).CreateRequest(context.Background(), directory.NewRequest{
		Pubkey: b64.EncodeToString(signPub), X25519: b64.EncodeToString(boxPub[:]), NameSealed: sealed,
		Platform: "ios", Class: clientproto.ClientLinkClass, Bind: b64.EncodeToString(clientproto.Bind(mac)), Code: inv.Code,
	})
	if err != nil || opened.Code != inv.Code {
		t.Fatalf("phone request under the invite code: %+v, %v", opened, err)
	}
	return inv, signPub, clientproto.CheckDigits(mac)
}

type invited struct {
	out  *pairScreenText
	done chan error
}

func (r *pairRig) invite(t *testing.T, typed io.Reader, opts phoneInviteOptions) invited {
	t.Helper()
	got := invited{out: &pairScreenText{}, done: make(chan error, 1)}
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go func() { got.done <- r.door(r.homeA, typed, got.out).invitePhone(ctx, opts) }()
	return got
}

func (i invited) end(t *testing.T) error {
	t.Helper()
	select {
	case err := <-i.done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatalf("`codeaf phone` did not finish; it printed:\n%s", i.out.String())
		return nil
	}
}

// ONB: `codeaf phone` prints a QR code and the same link, and the phone that
// opens it is paired with no digits and no approval on the computer.
func TestONBCodeafPhonePairsTheScanningPhoneInOneStep(t *testing.T) {
	rig := newPairRig(t)
	run := rig.invite(t, strings.NewReader(""), phoneInviteOptions{every: 5 * time.Millisecond})
	link := run.out.waitFor(t, `(workaf://pair\?\S+)`)[1]
	if screen := run.out.String(); !strings.Contains(screen, "▀") && !strings.Contains(screen, "▄") {
		t.Fatalf("no QR code above the link:\n%s", screen)
	}
	inv, signPub, _ := scanInvite(t, link, "iPhone")
	if err := run.end(t); err != nil {
		t.Fatalf("codeaf phone: %v\n%s", err, run.out.String())
	}
	for _, want := range []string{pair.ApprovedPhoneLine("iPhone"), "codeaf devices revoke 'iPhone'"} {
		if !strings.Contains(run.out.String(), want) {
			t.Fatalf("output lacked %q:\n%s", want, run.out.String())
		}
	}
	if strings.Contains(run.out.String(), "Check number") {
		t.Fatalf("the default invite asked for digits:\n%s", run.out.String())
	}
	decided, err := directory.NewLinkHTTP(rig.url, http.DefaultClient).GetRequest(context.Background(), inv.Code, 0)
	if err != nil || decided.State != directory.RequestApproved || decided.Grant == nil {
		t.Fatalf("decided = %+v, %v", decided, err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(*decided.Grant)
	grant, err := clientproto.OpenGrant(raw, inv.Key)
	if err != nil || grant.Check(clientproto.DeviceIDOf(signPub), inv.Code, signPub) != nil {
		t.Fatalf("grant under the invite key: %v", err)
	}
	rows, err := rig.approvalsAt(rig.homeA).Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, row := range rows {
		listed = listed || (row.Name == "iPhone" && row.Client)
	}
	if !listed {
		t.Fatalf("the paired phone is not listed: %+v", rows)
	}
	// The invite was single-use: a second phone with the same link is refused.
	if _, err := directory.NewLinkHTTP(inv.Sync, http.DefaultClient).CreateRequest(context.Background(), directory.NewRequest{
		Pubkey: decided.Pubkey, X25519: decided.X25519, NameSealed: decided.NameSealed, Platform: "ios",
		Class: clientproto.ClientLinkClass, Bind: decided.Bind, Code: inv.Code,
	}); !errors.Is(err, directory.ErrExists) {
		t.Fatalf("second use of the invite = %v, want ErrExists", err)
	}
}

// ONB: the stricter mode keeps the four check digits: the computer asks for the
// digits the phone shows and refuses a mismatch without pairing.
func TestONBCodeafPhoneConfirmModeChecksTheDigits(t *testing.T) {
	rig := newPairRig(t)
	in, typed := io.Pipe()
	t.Cleanup(func() { _ = typed.Close() })
	run := rig.invite(t, in, phoneInviteOptions{every: 5 * time.Millisecond, confirm: true})
	link := run.out.waitFor(t, `(workaf://pair\?\S+)`)[1]
	inv, _, check := scanInvite(t, link, "iPhone")
	run.out.waitFor(t, `four digits`)
	wrong := "0000"
	if check == wrong {
		wrong = "9999"
	}
	_, _ = io.WriteString(typed, wrong+"\n")
	if err := run.end(t); !errors.Is(err, pair.ErrCheckMismatch) {
		t.Fatalf("wrong digits = %v, want a check mismatch\n%s", err, run.out.String())
	}
	if r, _ := directory.NewLinkHTTP(rig.url, http.DefaultClient).GetRequest(context.Background(), inv.Code, 0); r.State != directory.RequestPending {
		t.Fatalf("a mismatch decided the request: %+v", r)
	}

	in2, typed2 := io.Pipe()
	t.Cleanup(func() { _ = typed2.Close() })
	run = rig.invite(t, in2, phoneInviteOptions{every: 5 * time.Millisecond, confirm: true})
	link = run.out.waitFor(t, `(workaf://pair\?\S+)`)[1]
	_, _, check = scanInvite(t, link, "Pixel")
	run.out.waitFor(t, `four digits`)
	_, _ = io.WriteString(typed2, check+"\n")
	if err := run.end(t); err != nil || !strings.Contains(run.out.String(), pair.ApprovedPhoneLine("Pixel")) {
		t.Fatalf("matching digits = %v\n%s", err, run.out.String())
	}
}

func TestONBCodeafPhoneExpires(t *testing.T) {
	rig := newPairRig(t)
	run := rig.invite(t, strings.NewReader(""), phoneInviteOptions{every: 5 * time.Millisecond, lifetime: 60 * time.Millisecond})
	if err := run.end(t); !errors.Is(err, pair.ErrInviteExpired) {
		t.Fatalf("unopened invite = %v, want ErrInviteExpired", err)
	}
}

func TestONBPhoneUsageNamesTheOneStepInviteFirst(t *testing.T) {
	if !strings.HasPrefix(strings.TrimSpace(phoneUsage), "codeaf phone [--confirm] [--via <address>] [--home dir]") ||
		!strings.Contains(phoneUsageLine, "codeaf phone [--confirm]") {
		t.Fatalf("phone usage does not lead with the invite:\n%s\n%s", phoneUsage, phoneUsageLine)
	}
	if err := runPhoneContext(context.Background(), []string{"--nope"}, &pairScreenText{}); err == nil {
		t.Fatal("an unknown flag was accepted")
	}
}

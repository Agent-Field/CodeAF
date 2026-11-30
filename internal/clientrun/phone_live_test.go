package clientrun

import (
	"context"
	"crypto/ecdh"
	"encoding/json"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/relay"
)

func TestPhoneLiveGrantPermitAndResource(t *testing.T) {
	g := newRig(t)
	g.enroll(t, []string{"agents.entries"}, PhoneMethods()...)
	if err := g.r.Step(context.Background()); err != nil {
		t.Fatal(err)
	}
	var watch atomic.Bool
	watch.Store(true)
	g.r.cfg.Permit = func(string) (bool, bool) { return watch.Load(), false }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	secret := g.r.secretKey()
	key, err := ecdh.X25519().NewPrivateKey(secret[:])
	if err != nil {
		t.Fatal(err)
	}
	address := os.Getenv("CODEAF_PHONE_TEST_CARRIER")
	if address == "" {
		address = g.url
	}
	registration, err := relay.Register(ctx, address, key)
	if err != nil {
		t.Fatal(err)
	}
	defer registration.Close()
	go g.r.acceptPhoneStreams(ctx, registration)
	phone, err := relay.DialDoor(ctx, address, registration.Name(), relay.DoorLive)
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	call := func(method, params string) clientproto.LiveReply {
		t.Helper()
		_ = phone.SetDeadline(time.Now().Add(5 * time.Second))
		pub, err := g.r.executorPublicKey()
		if err != nil {
			t.Fatal(err)
		}
		reply, err := clientproto.ExchangeLive(phone, g.client.Cert().DeviceID(), g.s.Cert().DeviceID(), g.priv, &pub, clientproto.LiveRequest{Method: method, Params: json.RawMessage(params)})
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	if got := call("phone.capabilities", "{}"); got.Error != "" || !got.Watch || got.Type {
		t.Fatalf("permits: %+v", got)
	}
	if got := call("spend.today", "{}"); got.Error != "method_denied" {
		t.Fatalf("grant bypass: %+v", got)
	}
	if got := call("agents.entries", `{"id":"elsewhere"}`); got.Error != "not_holder" {
		t.Fatalf("resource bypass: %+v", got)
	}
	watch.Store(false)
	if got := call("agents.entries", `{"id":"`+chat+`"}`); got.Error != "watch_denied" {
		t.Fatalf("watch bypass: %+v", got)
	}
}

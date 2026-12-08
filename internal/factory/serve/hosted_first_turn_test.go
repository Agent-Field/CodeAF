package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/remote"
)

const firstTurnLine = `{"kind":"call","id":7,"method":"FollowUp","payload":{"text":"Fix checkout.","client_id":"first-1"}}` + "\n"

// firstTurnDial opens chat's wire as who, holding its first message to expect.
func firstTurnDial(t *testing.T, srv *httptest.Server, rg *hostedRig, opened <-chan guestHostWire, who, chat, expect string) (*websocket.Conn, guestHostWire) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	address := wireURL(srv, chat) + "?" + url.Values{"expect_project": {expect}}.Encode()
	client, _, err := websocket.Dial(ctx, address, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + rg.tokens[who]}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.CloseNow() })
	host, _ := guestReceive(t, opened)
	guestWrite(t, client, guestTestHello)
	if hello := guestFrame(t, guestHostLine(t, host)); hello.Kind != "hello" {
		t.Fatalf("the host did not receive the hello: %+v", hello)
	}
	return client, host
}

// firstTurnQuiet fails when anything reaches the chat within a moment.
func firstTurnQuiet(t *testing.T, host guestHostWire) {
	t.Helper()
	select {
	case raw, ok := <-host.incoming:
		if ok {
			t.Fatalf("a frame reached the chat: %q", raw)
		}
	case <-time.After(300 * time.Millisecond):
	}
}

// firstTurnRefused reads the window's refusal of call 7 and answers its words.
func firstTurnRefused(t *testing.T, client *websocket.Conn) string {
	t.Helper()
	frame := guestFrame(t, guestRead(t, client, 5*time.Second))
	if frame.Kind != "result" || frame.ID != 7 || frame.Error == "" {
		t.Fatalf("the first message was answered %+v, want a refusal", frame)
	}
	return frame.Error
}

// A FIRST MESSAGE GOES ONLY WHERE IT WAS WRITTEN FOR. A window that holds its
// first message to a project (?expect_project=) has it reach the chat once
// while the chat is filed there, and refused, with nothing reaching the chat,
// once the chat has moved, even to a project the sender cannot see, whose
// refusal never names it. A move in progress holds the message until it is
// done, so the message lands before the move or is refused after it.
func TestHostedFirstMessageGoesOnlyWhereItWasWrittenFor(t *testing.T) {
	rg := newHostedRig(t)
	opened := recordGuestHostWires(rg)
	srv := httptest.NewServer(rg.h)
	t.Cleanup(srv.Close)
	checkout := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	billing := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Billing"})
	quiet := rg.wsOrg.create(t, "mia", api.WorkstreamNew{Name: "Quiet work"})
	createIn := func(project string) string {
		t.Helper()
		var out struct{ ID, Workstream string }
		rg.do(t, "abir", http.MethodPost, hostedSessionsPath+"?workstream="+project, -1, nil, http.StatusCreated, &out)
		if out.Workstream != project {
			t.Fatalf("created in %q, want %q", out.Workstream, project)
		}
		return out.ID
	}
	fileIn := func(chat, project string) {
		t.Helper()
		rg.do(t, "abir", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": project}, http.StatusOK, nil)
	}

	t.Run("a chat that stays where it was asked takes its first message once", func(t *testing.T) {
		chat := createIn(checkout.ID)
		client, host := firstTurnDial(t, srv, rg, opened, "abir", chat, checkout.ID)
		guestWrite(t, client, firstTurnLine)
		if got := guestHostLine(t, host); got != firstTurnLine {
			t.Fatalf("the chat received %q", got)
		}
		// Only the first message is held: the next goes as on any wire.
		next := strings.Replace(firstTurnLine, `"id":7`, `"id":8`, 1)
		guestWrite(t, client, next)
		if got := guestHostLine(t, host); got != next {
			t.Fatalf("the next message reached the chat as %q", got)
		}
		firstTurnQuiet(t, host)
	})

	t.Run("a chat moved after the window looked is sent nothing", func(t *testing.T) {
		chat := createIn(checkout.ID)
		client, host := firstTurnDial(t, srv, rg, opened, "abir", chat, checkout.ID)
		fileIn(chat, billing.ID)
		guestWrite(t, client, firstTurnLine)
		if words := firstTurnRefused(t, client); words != api.HostedFirstTurnMoved {
			t.Fatalf("refused with %q", words)
		}
		// A read still goes; the message stays held while the chat is elsewhere.
		guestWrite(t, client, guestCall(9, remote.MethodTranscript))
		if got := guestFrame(t, guestHostLine(t, host)); got.Method != remote.MethodTranscript {
			t.Fatalf("the read reached the chat as %+v", got)
		}
		guestWrite(t, client, firstTurnLine)
		if words := firstTurnRefused(t, client); words != api.HostedFirstTurnMoved {
			t.Fatalf("the second try was refused with %q", words)
		}
		firstTurnQuiet(t, host)
	})

	t.Run("an unfiled chat moved to a project its owner cannot see is sent nothing and the project is not named", func(t *testing.T) {
		chat := rg.create(t, "abir")
		if _, err := rg.st.SetHostedProject(chat, quiet.ID); err != nil {
			t.Fatal(err)
		}
		// Every read the owner has says the chat is in no project.
		var read struct{ Project string }
		rg.do(t, "abir", http.MethodGet, hostedSessionsPath+"/"+chat+"/project", -1, nil, http.StatusOK, &read)
		if read.Project != "" {
			t.Fatalf("the owner reads the hidden project %q", read.Project)
		}
		client, host := firstTurnDial(t, srv, rg, opened, "abir", chat, "")
		guestWrite(t, client, firstTurnLine)
		words := firstTurnRefused(t, client)
		if words != api.HostedFirstTurnMoved || strings.Contains(words, quiet.ID) || strings.Contains(words, quiet.Name) {
			t.Fatalf("refused with %q", words)
		}
		firstTurnQuiet(t, host)
	})

	t.Run("a move in progress holds the message, which then goes or is refused", func(t *testing.T) {
		for _, moved := range []bool{true, false} {
			chat := createIn(checkout.ID)
			client, host := firstTurnDial(t, srv, rg, opened, "abir", chat, checkout.ID)
			unlock := rg.h.hostedPlacementLock(chat)
			guestWrite(t, client, firstTurnLine)
			firstTurnQuiet(t, host)
			if moved {
				if _, err := rg.st.SetHostedProject(chat, billing.ID); err != nil {
					unlock()
					t.Fatal(err)
				}
			}
			unlock()
			if moved {
				if words := firstTurnRefused(t, client); words != api.HostedFirstTurnMoved {
					t.Fatalf("refused with %q", words)
				}
				firstTurnQuiet(t, host)
			} else if got := guestHostLine(t, host); got != firstTurnLine {
				t.Fatalf("after the lock the chat received %q", got)
			}
		}
	})

	t.Run("a wire that holds nothing is the plain proxy", func(t *testing.T) {
		chat := createIn(checkout.ID)
		fileIn(chat, billing.ID)
		client := guestDial(t, srv, rg.tokens["abir"], chat)
		host, _ := guestReceive(t, opened)
		guestWrite(t, client, guestTestHello+firstTurnLine)
		got := guestHostLine(t, host)
		for !strings.Contains(got, firstTurnLine) {
			got += guestHostLine(t, host)
		}
	})
}

// A FIRST MESSAGE IS HELD ON A SHARED WIRE AS ON THE OWNER'S. A person the
// chat is shared with to run it, who read where it is filed from their own
// list, has their first message reach the chat once while the chat is still
// there; a move after that read, one still in progress, or one into a project
// they cannot see, holds it with the same refusal the owner reads, and nothing
// reaches the chat. A call their verbs refuse is refused as always, and a
// message they may not send is never let through by the placement check.
func TestHostedFirstMessageIsHeldOnASharedRunWire(t *testing.T) {
	rg := newHostedRig(t)
	opened := recordGuestHostWires(rg)
	srv := httptest.NewServer(rg.h)
	t.Cleanup(srv.Close)
	// abir and santosh are both in Platform, which owns the projects the
	// chat is filed in; mia is not, and abir's private project is his alone.
	platform := &api.WorkstreamOwner{Kind: "team", ID: "tm_platform"}
	checkout := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout", Owner: platform})
	billing := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Billing", Owner: platform})
	secret := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Secret", Private: true})
	shared := func(project string) string {
		t.Helper()
		var out struct{ ID, Workstream string }
		rg.do(t, "abir", http.MethodPost, hostedSessionsPath+"?workstream="+project, -1, nil, http.StatusCreated, &out)
		hostedGrant(t, rg, "abir", out.ID, "santosh", "edit")
		hostedGrant(t, rg, "abir", out.ID, "mia", "view")
		return out.ID
	}
	fileIn := func(chat, project string) {
		t.Helper()
		rg.do(t, "abir", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": project}, http.StatusOK, nil)
	}
	// listed is where santosh's own list files the chat: what his window
	// holds its first message to.
	listed := func(who, chat string) string {
		t.Helper()
		var list struct {
			Shared []struct{ ID, Workstream string }
		}
		rg.do(t, who, http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &list)
		for _, row := range list.Shared {
			if row.ID == chat {
				return row.Workstream
			}
		}
		t.Fatalf("%s's list does not show %s", who, chat)
		return ""
	}
	wantCall := func(t *testing.T, host guestHostWire, id uint64) {
		t.Helper()
		if got := guestFrame(t, guestHostLine(t, host)); got.ID != id || got.Method != remote.MethodFollowUp {
			t.Fatalf("the chat received %+v, want call %d", got, id)
		}
	}

	t.Run("a chat that stays where it was read takes the first message once", func(t *testing.T) {
		chat := shared(checkout.ID)
		expect := listed("santosh", chat)
		if expect != checkout.ID {
			t.Fatalf("santosh's list files the chat in %q", expect)
		}
		client, host := firstTurnDial(t, srv, rg, opened, "santosh", chat, expect)
		guestWrite(t, client, firstTurnLine)
		wantCall(t, host, 7)
		guestWrite(t, client, strings.Replace(firstTurnLine, `"id":7`, `"id":8`, 1))
		wantCall(t, host, 8)
		firstTurnQuiet(t, host)
	})

	t.Run("a chat moved after the list read is sent nothing", func(t *testing.T) {
		chat := shared(checkout.ID)
		expect := listed("santosh", chat)
		fileIn(chat, billing.ID)
		client, host := firstTurnDial(t, srv, rg, opened, "santosh", chat, expect)
		guestWrite(t, client, firstTurnLine)
		if words := firstTurnRefused(t, client); words != api.HostedFirstTurnMoved {
			t.Fatalf("refused with %q", words)
		}
		// A read still goes, and the message stays held.
		guestWrite(t, client, guestCall(9, remote.MethodTranscript))
		if got := guestFrame(t, guestHostLine(t, host)); got.Method != remote.MethodTranscript {
			t.Fatalf("the read reached the chat as %+v", got)
		}
		guestWrite(t, client, firstTurnLine)
		if words := firstTurnRefused(t, client); words != api.HostedFirstTurnMoved {
			t.Fatalf("the second try was refused with %q", words)
		}
		firstTurnQuiet(t, host)
	})

	t.Run("a move in progress holds the message, which then goes or is refused", func(t *testing.T) {
		for _, moved := range []bool{true, false} {
			chat := shared(checkout.ID)
			client, host := firstTurnDial(t, srv, rg, opened, "santosh", chat, listed("santosh", chat))
			unlock := rg.h.hostedPlacementLock(chat)
			guestWrite(t, client, firstTurnLine)
			firstTurnQuiet(t, host)
			if moved {
				if _, err := rg.st.SetHostedProject(chat, billing.ID); err != nil {
					unlock()
					t.Fatal(err)
				}
			}
			unlock()
			if moved {
				if words := firstTurnRefused(t, client); words != api.HostedFirstTurnMoved {
					t.Fatalf("refused with %q", words)
				}
				firstTurnQuiet(t, host)
			} else {
				wantCall(t, host, 7)
			}
		}
	})

	t.Run("a chat moved into a project the guest cannot see is sent nothing and the project is not named", func(t *testing.T) {
		chat := shared("")
		expect := listed("santosh", chat)
		fileIn(chat, secret.ID)
		if now := listed("santosh", chat); now != "" {
			t.Fatalf("santosh reads the hidden project %q", now)
		}
		client, host := firstTurnDial(t, srv, rg, opened, "santosh", chat, expect)
		guestWrite(t, client, firstTurnLine)
		words := firstTurnRefused(t, client)
		if words != api.HostedFirstTurnMoved || strings.Contains(words, secret.ID) || strings.Contains(words, secret.Name) {
			t.Fatalf("refused with %q", words)
		}
		firstTurnQuiet(t, host)
	})

	t.Run("a guest who may not send is refused by their verbs, never let through", func(t *testing.T) {
		chat := shared(checkout.ID)
		client, host := firstTurnDial(t, srv, rg, opened, "mia", chat, checkout.ID)
		guestWrite(t, client, firstTurnLine)
		if words := firstTurnRefused(t, client); words != hostedGuestNeedsRun {
			t.Fatalf("a viewer's first message was refused with %q", words)
		}
		firstTurnQuiet(t, host)
	})
}

package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
)

// hostedTestCommits is how many chats the server made.
func hostedTestCommits(f *hostedTestServer) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.commits
}

// hostedTestHeldWires is the wires opened holding their first message, by the
// project they held it to.
func hostedTestHeldWires(f *hostedTestServer) []string {
	var held []string
	for _, request := range f.requests() {
		if _, query, ok := strings.Cut(request, "/wire?"); ok {
			held = append(held, query)
		}
	}
	return held
}

// A FIRST MESSAGE IS HELD TO ITS PROJECT ON THE WIRE, not only checked
// against the list before it. A chat moved after the retry read the list and
// before the message went is sent nothing, and named as misplaced where it is
// now; sending it there, once the person confirms, sends it once. An unfiled
// chat moved into a project its sender cannot see is listed as unfiled: the
// held message is refused all the same, and the chat is named misplaced in
// the same place it was asked for, which names no project. A chat that stays
// put takes its first message once.
func TestAppHostedFirstMessageIsHeldToItsProjectOnTheWire(t *testing.T) {
	held := []string{api.FeatureOrgCodingChatProject, api.FeatureOrgHostedFirstTurnPlace}

	t.Run("moved after the retry's look and before the send", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles, f.features = true, held
		f.refuseSend = "The session is still starting."
		w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
		ask := map[string]any{"org": hostedTestOrg, "text": "Fix checkout.", "workstream": "ws_checkout", "client_id": "draft-raced"}
		_, err := w.call("agents.create", ask)
		made := hostedTestMadeDetail(t, err)
		if made.Misplaced || made.Unconfirmed {
			t.Fatalf("a refused first message reads as %+v", made)
		}
		ask["chat"] = made.Agent
		f.mu.Lock()
		f.onWire = func() {
			f.mu.Lock()
			f.madeIn, f.onWire = hostedTestProject("ws_other"), nil
			f.mu.Unlock()
		}
		f.mu.Unlock()
		_, err = w.call("agents.create", ask)
		moved := hostedTestMadeDetail(t, err)
		if !moved.Misplaced || moved.Workstream != "ws_other" || err.Code != appwire.CodeConflict {
			t.Fatalf("a chat moved before the send = %v %+v, want misplaced in ws_other", err, moved)
		}
		if hostedTestAccepted(f) != 0 {
			t.Fatal("the first message ran in the project it was moved to")
		}
		// The person confirms the new place: the message goes there, once.
		ask["workstream"] = "ws_other"
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
		}
		if got := hostedTestHeldWires(f); !slices.Contains(got, "expect_project=ws_checkout") || !slices.Contains(got, "expect_project=ws_other") {
			t.Fatalf("the wires held their message to %v", got)
		}
	})

	t.Run("an unfiled chat moved into a project its sender cannot see", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles, f.features = true, held
		f.refuseSend = "The session is still starting."
		w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
		ask := map[string]any{"org": hostedTestOrg, "text": "Fix checkout.", "client_id": "draft-hidden"}
		_, err := w.call("agents.create", ask)
		ask["chat"] = hostedTestMadeChat(t, err)
		f.mu.Lock()
		f.stored = hostedTestProject("ws_secret")
		f.mu.Unlock()
		_, err = w.call("agents.create", ask)
		moved := hostedTestMadeDetail(t, err)
		if !moved.Misplaced || moved.Workstream != "" {
			t.Fatalf("a chat moved out of sight = %v %+v, want misplaced where it was asked", err, moved)
		}
		raw, _ := json.Marshal(err)
		if strings.Contains(string(raw), "ws_secret") {
			t.Fatalf("the refusal names the hidden project: %s", raw)
		}
		if hostedTestAccepted(f) != 0 {
			t.Fatal("the first message ran in a project its sender cannot see")
		}
	})

	t.Run("a chat that stays put takes its first message once", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles, f.features = true, held
		w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]any{
			"org": hostedTestOrg, "text": "Fix checkout.", "workstream": "ws_checkout", "client_id": "draft-stable"})
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
		}
		if got := hostedTestHeldWires(f); !slices.Equal(got, []string{"expect_project=ws_checkout"}) {
			t.Fatalf("the wires held their message to %v", got)
		}
	})
}

// A FIRST MESSAGE IS HELD ON A SHARED CONNECTION AS ON THE OWNER'S. A made
// chat its creator's list now shows as shared with them (someone else holds
// it, and they may run it) is retried on a wire that holds the message to the
// project asked for all the same: a move after the retry's look sends nothing
// and names the chat misplaced where the list shows it now, and sending it
// there, once the person confirms, sends it once.
func TestAppHostedFirstMessageIsHeldOnASharedConnection(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.messageFiles, f.features = true, []string{api.FeatureOrgCodingChatProject, api.FeatureOrgHostedFirstTurnPlace}
	f.refuseSend = "The session is still starting."
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	ask := map[string]any{"org": hostedTestOrg, "text": "Fix checkout.", "workstream": "ws_checkout", "client_id": "draft-shared"}
	_, err := w.call("agents.create", ask)
	ask["chat"] = hostedTestMadeChat(t, err)
	shared := func(project string) string {
		return `{"sessions":[],"shared":[{"id":"` + f.session + `","access":"shared","owner":"noor","role":"edit","verbs":["view","run"],"workstream":"` + project + `"}]}`
	}
	f.mu.Lock()
	f.list = shared("ws_checkout")
	f.onWire = func() {
		f.mu.Lock()
		f.madeIn, f.list, f.onWire = hostedTestProject("ws_other"), shared("ws_other"), nil
		f.mu.Unlock()
	}
	f.mu.Unlock()
	_, err = w.call("agents.create", ask)
	moved := hostedTestMadeDetail(t, err)
	if !moved.Misplaced || moved.Workstream != "ws_other" || err.Code != appwire.CodeConflict {
		t.Fatalf("a shared chat moved before the send = %v %+v, want misplaced in ws_other", err, moved)
	}
	if hostedTestAccepted(f) != 0 {
		t.Fatal("the first message ran in the project the shared chat was moved to")
	}
	ask["workstream"] = "ws_other"
	hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
	if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
		t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
	}
	if got := hostedTestHeldWires(f); !slices.Contains(got, "expect_project=ws_checkout") || !slices.Contains(got, "expect_project=ws_other") {
		t.Fatalf("the shared wires held their message to %v", got)
	}
}

// AN UNSURE FIRST MESSAGE OUTLASTS A RESTART. On a session host that keeps no
// message ids, a first message that was taken, whose answer was lost and that
// the chat's history does not show yet, is still unconfirmed to the app that
// starts after this one: its retry sends nothing. The window's own word that
// it may have gone holds for an app with no record of it at all. A send the
// host refused outright is still sent again, and a deliberate resend sends
// once.
func TestAppHostedUnsureFirstMessageOutlastsARestart(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.history = []session.DisplayEntry{}
	f.dropOnSend, f.dropUnrecorded = true, true
	state := filepath.Join(t.TempDir(), "app.json")
	w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
	ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-restart"}
	_, err := w.call("agents.create", ask)
	if made := hostedTestMadeDetail(t, err); !made.Unconfirmed {
		t.Fatalf("a lost answer on a host without ids reads as %+v", made)
	}
	ask["chat"] = hostedTestMadeChat(t, err)
	f.mu.Lock()
	f.dropOnSend = false
	f.mu.Unlock()
	hostedTestSent(f)

	// The app restarts: a new process on the same file, with nothing in memory.
	again, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
	if _, err := again.call("agents.create", ask); err == nil || err.Code != appwire.CodeUncertain || !hostedTestMadeDetail(t, err).Unconfirmed {
		t.Fatalf("a retry after a restart = %v, want unconfirmed", err)
	}
	// An app with no record, told by the window that the send may have gone.
	fresh, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	told := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-restart", "chat": ask["chat"], "unconfirmed": true}
	if _, err := fresh.call("agents.create", told); err == nil || err.Code != appwire.CodeUncertain {
		t.Fatalf("a retry the window says may have gone = %v, want unconfirmed", err)
	}
	if made, sent, accepted := hostedTestMade(f), hostedTestSent(f), hostedTestAccepted(f); made != 1 || sent != 0 || accepted != 1 {
		t.Fatalf("chats made = %d, later sends = %d, turns = %d; want 1, 0, 1", made, sent, accepted)
	}
	// The person opened the chat, saw nothing, and chose to send it again.
	ask["resend"] = true
	hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask)
	if sent := hostedTestSent(f); sent != 1 {
		t.Fatalf("a deliberate resend sent %d messages, want 1", sent)
	}

	t.Run("a send refused outright is sent again after a restart", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.history = []session.DisplayEntry{}
		f.refuseSend = "The session is still starting."
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-refused"}
		_, err := w.call("agents.create", ask)
		if made := hostedTestMadeDetail(t, err); made.Unconfirmed {
			t.Fatalf("a refused send reads as %+v", made)
		}
		ask["chat"] = hostedTestMadeChat(t, err)
		again, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask)
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, turns = %d; want one of each", made, accepted)
		}
	})
}

// A HOSTED CHAT CREATE IS SAFE TO TRY AGAIN. A server that made the chat and
// lost its answer is sent the same start again under the same key, answers
// with the chat it made, and that chat takes its first message once, however
// many tries arrive together. A new start is a new key. A server that keeps no
// create keys is asked, by its list, whether the lost try made a chat: it did,
// so nothing is made until the person chooses to start a new chat. And a chat
// this app made whose answer the window lost is given to the next try from
// this app's own record, after a restart too, with no second create.
func TestAppHostedCreateIsSafeToTryAgain(t *testing.T) {
	t.Run("a lost answer from a server that keeps keys", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles, f.dedupe = true, true
		f.features = []string{api.FeatureOrgHostedCreateKey}
		f.dropCreate = true
		w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-lost-create"}
		if _, err := w.call("agents.create", ask); err == nil || err.Detail != nil {
			t.Fatalf("a create whose answer was lost = %v, want a plain failure", err)
		}
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		ids := make([]string, 4)
		var wg sync.WaitGroup
		for i := range ids {
			wg.Go(func() {
				raw, err := w.call("agents.create", ask)
				if err != nil {
					t.Errorf("try %d: %v", i, err)
					return
				}
				var got struct{ Agent hostedTestRow }
				_ = json.Unmarshal(raw, &got)
				ids[i] = got.Agent.ID
			})
		}
		wg.Wait()
		for _, id := range ids {
			if id != f.session+"_"+hostedTestOrg {
				t.Fatalf("the tries answered %v", ids)
			}
		}
		if commits, accepted := hostedTestCommits(f), hostedTestAccepted(f); commits != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", commits, accepted)
		}
		for _, request := range f.requests() {
			if strings.HasPrefix(request, "POST ") && !strings.Contains(request, "operation=draft-lost-create") {
				t.Fatalf("a try went without its key: %s", request)
			}
		}
		// A new start is a new key, and a new chat.
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]any{"org": hostedTestOrg, "text": "Something else.", "client_id": "draft-new"})
		if hostedTestCommits(f) != 2 {
			t.Fatalf("a new start made %d chats in all, want 2", hostedTestCommits(f))
		}
	})

	t.Run("a lost answer from a server that keeps no keys", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.dropCreate = true
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-old-server"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		again, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		_, err := again.call("agents.create", ask)
		raw, _ := json.Marshal(err)
		if err == nil || err.Code != appwire.CodeUncertain || !strings.Contains(string(raw), appwire.ReasonHostedCreateUnconfirmed) {
			t.Fatalf("a retry after a lost create = %v, want unconfirmed", err)
		}
		if hostedTestCommits(f) != 1 || hostedTestAccepted(f) != 0 {
			t.Fatalf("chats made = %d, turns = %d; want 1, 0", hostedTestCommits(f), hostedTestAccepted(f))
		}
		ask["resend"] = true
		hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask)
		if hostedTestCommits(f) != 2 || hostedTestAccepted(f) != 1 {
			t.Fatalf("a chosen new start: chats made = %d, turns = %d; want 2, 1", hostedTestCommits(f), hostedTestAccepted(f))
		}
	})

	t.Run("a chat this app made is given to the next try after a restart", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.refuseSend = "The session is still starting."
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-adopt"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a refused first message succeeded")
		}
		// The window lost the answer that named the chat, and the app restarted.
		again, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		got := hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask).Agent
		if got.ID != f.session+"_"+hostedTestOrg || hostedTestMade(f) != 1 || hostedTestAccepted(f) != 1 {
			t.Fatalf("the try = %+v, chats made = %d, turns = %d; want the made chat, 1, 1", got.Agent, hostedTestMade(f), hostedTestAccepted(f))
		}
		if _, err := again.call("agents.create", map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-adopt", "model": "model-b"}); err == nil || err.Code != appwire.CodeConflict {
			t.Fatalf("the same start asking for another model = %v, want refused", err)
		}
	})
}

// A START IS THE SIGNED-IN ACCOUNT'S OWN. A start one account left part-way
// (its chat made and its first message refused, or its create's answer lost)
// is not found by another account signed in on the same connection with the
// same start's name: that account's try is a new start of its own, made on the
// server, and never given the earlier account's chat or held back by its lost
// create. A refreshed sign-in for the same account still finds its own start.
func TestAppHostedStartIsTheSignedInAccountsOwn(t *testing.T) {
	t.Run("a made chat is given only to the account that made it", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.features = []string{api.FeatureOrgHostedCreateKey}
		f.refuseSend = "The session is still starting."
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, b := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-account"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a refused first message succeeded")
		}
		if hostedTestCommits(f) != 1 || hostedTestAccepted(f) != 0 {
			t.Fatalf("chats made = %d, turns = %d; want 1, 0", hostedTestCommits(f), hostedTestAccepted(f))
		}
		// Another account signs in on the same connection, and its window tries
		// a start under the same name: it is that account's own new start.
		b.factoryHub().hold(hostedTestOrg, f.signIn("bob"), time.Hour)
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if commits, accepted := hostedTestCommits(f), hostedTestAccepted(f); commits != 2 || accepted != 1 {
			t.Fatalf("after the other account's try: chats made = %d, turns = %d; want 2, 1", commits, accepted)
		}
		posts := 0
		for _, request := range f.requests() {
			if strings.HasPrefix(request, "POST ") {
				posts++
			}
		}
		if posts != 2 {
			t.Fatalf("creates sent = %d, want 2: the other account's try was answered from the first account's record", posts)
		}
	})

	t.Run("a refreshed sign-in for the same account still finds its start", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.refuseSend = "The session is still starting."
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-refresh"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a refused first message succeeded")
		}
		// The app restarts holding a new sign-in for the same account.
		again, _, _ := hostedTestBackendAt(t, f.server.URL, f.signIn("ann"), state)
		got := hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask).Agent
		if got.ID != f.session+"_"+hostedTestOrg || hostedTestMade(f) != 1 || hostedTestAccepted(f) != 1 {
			t.Fatalf("the try = %+v, chats made = %d, turns = %d; want the made chat, 1, 1", got.Agent, hostedTestMade(f), hostedTestAccepted(f))
		}
	})

	t.Run("a lost create holds back only the account that lost it", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.dropCreate = true
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, b := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-lost-account"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		// The same account is still held back: its lost create may have made it.
		if _, err := w.call("agents.create", ask); err == nil || err.Code != appwire.CodeUncertain {
			t.Fatalf("the same account's retry = %v, want unconfirmed", err)
		}
		// Another account on the same connection starts its own chat.
		b.factoryHub().hold(hostedTestOrg, f.signIn("bob"), time.Hour)
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if commits, accepted := hostedTestCommits(f), hostedTestAccepted(f); commits != 2 || accepted != 1 {
			t.Fatalf("chats made = %d, turns = %d; want 2, 1", commits, accepted)
		}
	})
}

// hostedTestCallerChanged is whether a refusal is the engine's word that the
// sign-in it holds names another account than the start's.
func hostedTestCallerChanged(err *appwire.Error) bool {
	if err == nil {
		return false
	}
	raw, _ := json.Marshal(err.Detail)
	var said appwire.HostedCallerChanged
	return json.Unmarshal(raw, &said) == nil && said.Reason == appwire.ReasonHostedCallerChanged && err.Code == appwire.CodeConflict
}

// hostedTestWires is how many times the chat's wire was opened.
func hostedTestWires(f *hostedTestServer) int {
	wires := 0
	for _, request := range f.requests() {
		if strings.Contains(request, "/wire") {
			wires++
		}
	}
	return wires
}

// hostedTestSwapSignIn makes the organization's held sign-in token, once, as
// the nth request for path arrives from here on.
func hostedTestSwapSignIn(f *hostedTestServer, b *appBackend, path string, nth int, token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onRequest = func(r *http.Request) {
		if r.URL.Path != path {
			return
		}
		if nth--; nth > 0 {
			return
		}
		f.mu.Lock()
		f.onRequest = nil
		f.mu.Unlock()
		b.factoryHub().hold(hostedTestOrg, token, time.Hour)
	}
}

// A PENDING SEND GOES ONLY AS THE ACCOUNT ITS START WAS TRIED AS. The window
// names that account (caller) and the engine asks the server who its own
// sign-in is, with that sign-in, before anything else and again before a wire
// is opened with any other sign-in. Two accounts that may both run the chat:
// a sign-in changed to the other one after the window looked, or after the
// engine's last look and before the wire (here, as it reads the server's
// features between its list read and the wire), stops the send with nothing
// sent; a refreshed sign-in for the same account at either moment still sends
// once. A create the server answers with an earlier try's chat (a repeat of
// the start's key) is held to its account on the wire the same way.
func TestAppHostedPendingSendGoesOnlyAsItsAccount(t *testing.T) {
	// partial is a start whose chat ann's sign-in made and whose first
	// message the chat refused: the window's next try names the chat.
	partial := func(t *testing.T) (*hostedTestServer, *actionWire, *appBackend, map[string]any) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.refuseSend = "The session is still starting."
		w, _, b := hostedTestBackendAt(t, f.server.URL, f.bearer, filepath.Join(t.TempDir(), "app.json"))
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-pending", "caller": "ann"}
		_, err := w.call("agents.create", ask)
		ask["chat"] = hostedTestMadeChat(t, err)
		return f, w, b, ask
	}
	refused := func(t *testing.T, f *hostedTestServer, w *actionWire, ask map[string]any) {
		t.Helper()
		wires := hostedTestWires(f)
		_, err := w.call("agents.create", ask)
		if !hostedTestCallerChanged(err) {
			t.Fatalf("a send as another account = %v, want refused as caller_changed", err)
		}
		if accepted, opened := hostedTestAccepted(f), hostedTestWires(f)-wires; accepted != 0 || opened != 0 {
			t.Fatalf("after the refusal: first turns = %d, wires opened = %d; want none", accepted, opened)
		}
	}

	t.Run("the other account signed in after the window looked", func(t *testing.T) {
		f, w, b, ask := partial(t)
		b.factoryHub().hold(hostedTestOrg, f.signIn("bob"), time.Hour)
		refused(t, f, w, ask)
	})

	t.Run("the other account signed in after the engine looked and before the wire", func(t *testing.T) {
		f, w, b, ask := partial(t)
		hostedTestSwapSignIn(f, b, appFactoryFeaturesRoute, 1, f.signIn("bob"))
		refused(t, f, w, ask)
		// Ann signs in again, and the sign-in is refreshed between the
		// engine's look and the wire: the pending send goes, once.
		b.factoryHub().hold(hostedTestOrg, f.signIn("ann"), time.Hour)
		hostedTestSwapSignIn(f, b, appFactoryFeaturesRoute, 1, f.signIn("ann"))
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
		}
	})

	t.Run("a refreshed sign-in for the same account after the window looked still sends once", func(t *testing.T) {
		f, w, b, ask := partial(t)
		b.factoryHub().hold(hostedTestOrg, f.signIn("Ann"), time.Hour)
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
		}
	})

	t.Run("a repeat of the start's key is held to its account on the wire", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles, f.dedupe = true, true
		f.features = []string{api.FeatureOrgHostedCreateKey}
		f.dropCreate = true
		w, _, b := hostedTestBackendAt(t, f.server.URL, f.bearer, filepath.Join(t.TempDir(), "app.json"))
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-repeat", "operation": "start-repeat", "caller": "ann"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		// The create goes as ann and is answered with ann's chat; bob signs
		// in before the chat's wire is opened (the second features read: the
		// first is the create's own, before it is sent).
		hostedTestSwapSignIn(f, b, appFactoryFeaturesRoute, 2, f.signIn("bob"))
		refused(t, f, w, ask)
		b.factoryHub().hold(hostedTestOrg, f.signIn("ann"), time.Hour)
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if commits, accepted := hostedTestCommits(f), hostedTestAccepted(f); commits != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", commits, accepted)
		}
	})

	t.Run("a window that names no account is answered as before", func(t *testing.T) {
		f, w, b, ask := partial(t)
		delete(ask, "caller")
		asked := func() int {
			n := 0
			for _, request := range f.requests() {
				if request == "GET /v1/me" {
					n++
				}
			}
			return n
		}
		before := asked()
		b.factoryHub().hold(hostedTestOrg, f.signIn("bob"), time.Hour)
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if asked() != before || hostedTestAccepted(f) != 1 {
			t.Fatalf("asked who is signed in %d more times, first turns = %d; want 0, 1", asked()-before, hostedTestAccepted(f))
		}
	})

	// It has no account to ask about, so its try is held to the one sign-in
	// it began with, as a fresh create's is: a sign-in changed during the try
	// sends nothing, and the next try goes as before.
	t.Run("a window that names no account is held to the sign-in its try began with", func(t *testing.T) {
		f, w, b, ask := partial(t)
		delete(ask, "caller")
		hostedTestSwapSignIn(f, b, appFactoryFeaturesRoute, 1, f.signIn("bob"))
		wires := hostedTestWires(f)
		_, err := w.call("agents.create", ask)
		if chat := hostedTestMadeChat(t, err); chat != ask["chat"] || err.Code != appwire.CodeConflict || !strings.Contains(err.Message, "sign-in") {
			t.Fatalf("a try whose sign-in changed during it = %v, want the chat named and the changed sign-in said", err)
		}
		if accepted, opened := hostedTestAccepted(f), hostedTestWires(f)-wires; accepted != 0 || opened != 0 {
			t.Fatalf("after the refusal: first turns = %d, wires opened = %d; want none", accepted, opened)
		}
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if hostedTestAccepted(f) != 1 {
			t.Fatalf("first turns after the next try = %d, want 1", hostedTestAccepted(f))
		}
	})
}

// hostedTestOpenRace is a fresh create whose answer the server held while
// something else happened to the chat it had just made and listed.
type hostedTestOpenRace struct {
	f    *hostedTestServer
	w    *actionWire
	b    *appBackend
	chat string
}

// open is the person opening the listed chat, as any window does.
func (r hostedTestOpenRace) open(t *testing.T) {
	t.Helper()
	hostedTestCall[struct{ Agent hostedTestRow }](t, r.w, "agents.open", map[string]string{"id": r.chat})
}

// hostedTestCreateWhileOpened starts a chat in ws_checkout with ann's sign-in,
// from a window that names caller ("": a window that names no account), on a
// server that lists features (it files the chat there, and with
// api.FeatureOrgHostedFirstTurnPlace holds its first message to that project
// on the wire), and runs during while the create's answer is held (the chat
// is made and listed). What during returns, if anything, runs once the answer
// has gone. It answers the create's own result.
func hostedTestCreateWhileOpened(t *testing.T, features []string, caller string, during func(r hostedTestOpenRace) func()) (hostedTestOpenRace, *appwire.Error) {
	t.Helper()
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.messageFiles, f.features = true, features
	w, _, b := hostedTestBackendAt(t, f.server.URL, f.bearer, filepath.Join(t.TempDir(), "app.json"))
	r := hostedTestOpenRace{f: f, w: w, b: b, chat: f.session + "_" + hostedTestOrg}
	made, answer := make(chan struct{}), make(chan struct{})
	f.mu.Lock()
	f.onCreate = func() {
		close(made)
		select {
		case <-answer:
		case <-time.After(20 * time.Second):
		}
	}
	f.mu.Unlock()
	ask := map[string]any{"org": hostedTestOrg, "text": "Fix checkout.", "workstream": "ws_checkout", "client_id": "draft-opened"}
	if caller != "" {
		ask["caller"] = caller
	}
	done := make(chan *appwire.Error, 1)
	go func() {
		_, err := w.call("agents.create", ask)
		done <- err
	}()
	select {
	case <-made:
	case <-time.After(10 * time.Second):
		t.Fatal("the create never reached the server")
	}
	after := during(r)
	close(answer)
	if after != nil {
		after()
	}
	select {
	case err := <-done:
		return r, err
	case <-time.After(20 * time.Second):
		t.Fatal("the create did not answer")
		return r, nil
	}
}

// A FRESH CREATE'S FIRST MESSAGE PASSES THE SAME GATE AS A RESUMED ONE'S. The
// server lists a chat from the moment it makes it, so an ordinary open can
// attach to it while the create's answer is still on its way: a wire with no
// hold on the first message, on whatever sign-in is held then. The create
// sends its first message on that wire only where it carries what the send
// requires. A chat moved before the send is sent nothing. Another account's
// sign-in is refused as caller_changed with nothing sent, also when it comes
// after the create's own last look at the sign-in. A refreshed sign-in for
// the same account sends the message once. A wire that already carries all
// of it is used as it is. A window that names no account is held to the one
// sign-in its create began with.
func TestAppHostedFreshCreateChecksAWireAnOrdinaryOpenAttached(t *testing.T) {
	held := []string{api.FeatureOrgCodingChatProject, api.FeatureOrgHostedFirstTurnPlace}
	t.Run("a chat moved before the send is sent nothing", func(t *testing.T) {
		r, err := hostedTestCreateWhileOpened(t, held, "ann", func(r hostedTestOpenRace) func() {
			r.open(t)
			r.f.mu.Lock()
			r.f.madeIn = hostedTestProject("ws_other")
			r.f.mu.Unlock()
			return nil
		})
		moved := hostedTestMadeDetail(t, err)
		if !moved.Misplaced || moved.Workstream != "ws_other" || err.Code != appwire.CodeConflict {
			t.Fatalf("a chat moved before its first message = %v %+v, want misplaced in ws_other", err, moved)
		}
		if hostedTestAccepted(r.f) != 0 {
			t.Fatal("the first message went over the opened wire, which held it to no project")
		}
		if got := hostedTestHeldWires(r.f); !slices.Equal(got, []string{"expect_project=ws_checkout"}) {
			t.Fatalf("the wires held their message to %v, want the create's own held to ws_checkout", got)
		}
	})

	t.Run("another account's sign-in is refused", func(t *testing.T) {
		wires := 0
		r, err := hostedTestCreateWhileOpened(t, held, "ann", func(r hostedTestOpenRace) func() {
			r.b.factoryHub().hold(hostedTestOrg, r.f.signIn("bob"), time.Hour)
			r.open(t)
			wires = hostedTestWires(r.f)
			return nil
		})
		if !hostedTestCallerChanged(err) {
			t.Fatalf("a first message over another account's wire = %v, want refused as caller_changed", err)
		}
		if accepted, opened := hostedTestAccepted(r.f), hostedTestWires(r.f)-wires; accepted != 0 || opened != 0 {
			t.Fatalf("after the refusal: first turns = %d, wires opened = %d; want none", accepted, opened)
		}
	})

	t.Run("another account signed in after the create's last look is refused", func(t *testing.T) {
		wires := 0
		r, err := hostedTestCreateWhileOpened(t, held, "ann", func(r hostedTestOpenRace) func() {
			// The chat's gate is held, as an ordinary open holds it, so the
			// create waits at it once it has made the chat and checked what
			// it could before it.
			a, err := r.b.find(r.chat)
			if err != nil {
				t.Fatal(err)
			}
			a.gate.Lock()
			return func() {
				defer a.gate.Unlock()
				deadline := time.Now().Add(10 * time.Second)
				for kept := false; !kept && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
					_ = r.b.state.read(func(f *appStateFile) {
						for _, row := range f.HostedCreates {
							kept = kept || row.Chat != ""
						}
					})
				}
				time.Sleep(200 * time.Millisecond)
				// Bob signs in, and the open attaches with his sign-in.
				r.b.factoryHub().hold(hostedTestOrg, r.f.signIn("bob"), time.Hour)
				if _, err := r.b.ensureHosted(a); err != nil {
					t.Error(err)
				}
				wires = hostedTestWires(r.f)
			}
		})
		if !hostedTestCallerChanged(err) {
			t.Fatalf("a first message over another account's wire = %v, want refused as caller_changed", err)
		}
		if accepted, opened := hostedTestAccepted(r.f), hostedTestWires(r.f)-wires; accepted != 0 || opened != 0 {
			t.Fatalf("after the refusal: first turns = %d, wires opened = %d; want none", accepted, opened)
		}
	})

	t.Run("a refreshed sign-in for the same account sends once", func(t *testing.T) {
		r, err := hostedTestCreateWhileOpened(t, held, "ann", func(r hostedTestOpenRace) func() {
			r.open(t)
			r.b.factoryHub().hold(hostedTestOrg, r.f.signIn("ann"), time.Hour)
			return nil
		})
		if err != nil {
			t.Fatalf("the create after a refresh for the same account = %v, want its first message sent", err)
		}
		if made, accepted := hostedTestMade(r.f), hostedTestAccepted(r.f); made != 1 || accepted != 1 {
			t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
		}
		if got := hostedTestHeldWires(r.f); !slices.Equal(got, []string{"expect_project=ws_checkout"}) {
			t.Fatalf("the wires held their message to %v, want the create's own held to ws_checkout", got)
		}
	})

	t.Run("a window that names no account is held to the sign-in it began with", func(t *testing.T) {
		wires := 0
		r, err := hostedTestCreateWhileOpened(t, held, "", func(r hostedTestOpenRace) func() {
			r.b.factoryHub().hold(hostedTestOrg, r.f.signIn("bob"), time.Hour)
			r.open(t)
			wires = hostedTestWires(r.f)
			return nil
		})
		if chat := hostedTestMadeChat(t, err); chat != r.chat || err.Code != appwire.CodeConflict || !strings.Contains(err.Message, "sign-in") {
			t.Fatalf("a first message over another sign-in's wire = %v, want the chat named and the changed sign-in said", err)
		}
		if accepted, opened := hostedTestAccepted(r.f), hostedTestWires(r.f)-wires; accepted != 0 || opened != 0 {
			t.Fatalf("after the refusal: first turns = %d, wires opened = %d; want none", accepted, opened)
		}
	})

	t.Run("a wire that carries what the send requires is used as it is", func(t *testing.T) {
		wires := 0
		// This server holds no first message on the wire, so the open's wire,
		// on the start's own sign-in, carries all the send needs.
		r, err := hostedTestCreateWhileOpened(t, []string{api.FeatureOrgCodingChatProject}, "ann", func(r hostedTestOpenRace) func() {
			r.open(t)
			wires = hostedTestWires(r.f)
			return nil
		})
		if err != nil {
			t.Fatalf("the create = %v, want its first message sent", err)
		}
		if accepted, opened := hostedTestAccepted(r.f), hostedTestWires(r.f)-wires; accepted != 1 || opened != 0 {
			t.Fatalf("first turns = %d, wires opened by the create = %d; want 1, 0", accepted, opened)
		}
	})
}

// hostedTestLegacyStart leaves the app file at state as a build before starts
// were kept per account left it: op's start kept under the organization alone.
func hostedTestLegacyStart(t *testing.T, state, op string, row appHostedCreate) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"hosted_creates": map[string]appHostedCreate{hostedTestOrg + "/" + op: row}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// hostedTestHeldUnconfirmed fails unless err holds the start because an
// earlier try may already have made its chat.
func hostedTestHeldUnconfirmed(t *testing.T, err *appwire.Error, what string) {
	t.Helper()
	raw, _ := json.Marshal(err)
	if err == nil || err.Code != appwire.CodeUncertain || !strings.Contains(string(raw), appwire.ReasonHostedCreateUnconfirmed) {
		t.Fatalf("%s = %v, want held as unconfirmed", what, err)
	}
}

// hostedTestListedBeforeMade is whether the server's list was read before
// the first create was sent.
func hostedTestListedBeforeMade(f *hostedTestServer) bool {
	for _, request := range f.requests() {
		switch {
		case request == "GET /v1/hosted/sessions":
			return true
		case strings.HasPrefix(request, "POST /v1/hosted/sessions"):
			return false
		}
	}
	return false
}

// A START AN EARLIER BUILD KEPT FOR NO ACCOUNT KEEPS ITS UNCERTAINTY across
// the upgrade. A start whose create's answer was lost, kept by the earlier
// build under the organization and its operation alone, is held on a server
// that keeps no create keys while the signed-in account's list shows a chat
// made since, after a restart too, and nothing is made until the person
// chooses to start a new chat. With no such chat in the list it is made, once.
// One whose chat was made is never opened from the old record (who made it is
// unknown): it is held until the person chooses. Its operation asking for
// something else is refused. One past its seven days is not read. And whether
// the server was sent its key is unknown, so on a server that keeps create
// keys it is held the same way, and never answered with the old record's chat.
func TestAppHostedStartAnEarlierBuildKeptKeepsItsUncertainty(t *testing.T) {
	t.Run("a lost create on a server that keeps no keys is held after the upgrade", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		// The earlier build's create made the chat, and its answer was lost.
		f.madeIn, f.commits = hostedTestProject(""), 1
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy", appHostedCreate{ClientID: "draft-legacy", Started: time.Now().Add(-time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy"}
		_, err := w.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "the upgraded app's retry")
		again, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		_, err = again.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "a retry after another restart")
		if made, commits, accepted := hostedTestMade(f), hostedTestCommits(f), hostedTestAccepted(f); made != 0 || commits != 1 || accepted != 0 || hostedTestWired(f) {
			t.Fatalf("creates sent = %d, chats = %d, turns = %d, wire opened = %v; want 0, 1, 0, false", made, commits, accepted, hostedTestWired(f))
		}
		// The person looked, and chose to start a new chat.
		ask["resend"] = true
		hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask)
		if made, commits, accepted := hostedTestMade(f), hostedTestCommits(f), hostedTestAccepted(f); made != 1 || commits != 2 || accepted != 1 {
			t.Fatalf("a chosen new start: creates sent = %d, chats = %d, turns = %d; want 1, 2, 1", made, commits, accepted)
		}
	})

	t.Run("a lost create is made once the account's own list shows no chat since", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy-none", appHostedCreate{ClientID: "draft-legacy-none", Started: time.Now().Add(-time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy-none"}
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if !hostedTestListedBeforeMade(f) {
			t.Fatalf("the create was sent before the list was read: %v", f.requests())
		}
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("creates sent = %d, turns = %d; want one of each", made, accepted)
		}
	})

	t.Run("a made chat is never opened from the old record", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.madeIn, f.commits = hostedTestProject(""), 1
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy-made", appHostedCreate{Chat: f.session + "_" + hostedTestOrg, ClientID: "draft-legacy-made", Started: time.Now().Add(-time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy-made"}
		_, err := w.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "a try of a start the earlier build made a chat for")
		if made, commits := hostedTestMade(f), hostedTestCommits(f); made != 0 || commits != 1 || hostedTestWired(f) {
			t.Fatalf("creates sent = %d, chats = %d, wire opened = %v; want 0, 1, false", made, commits, hostedTestWired(f))
		}
		ask["resend"] = true
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("a chosen new start: creates sent = %d, turns = %d; want 1, 1", made, accepted)
		}
	})

	t.Run("its operation asking for something else is refused", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy-model", appHostedCreate{Model: "model-a", ClientID: "draft-legacy-model", Started: time.Now().Add(-time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy-model", "model": "model-b"}
		if _, err := w.call("agents.create", ask); err == nil || err.Code != appwire.CodeConflict {
			t.Fatalf("the operation asking for another model = %v, want refused", err)
		}
		if made := hostedTestMade(f); made != 0 {
			t.Fatalf("creates sent = %d, want 0", made)
		}
	})

	t.Run("one past its seven days is not read", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.madeIn, f.commits = hostedTestProject(""), 1
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy-old", appHostedCreate{Chat: orgID('b') + "_" + hostedTestOrg, ClientID: "draft-legacy-old", Started: time.Now().Add(-appHostedKeep - time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy-old"}
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
			t.Fatalf("creates sent = %d, turns = %d; want one of each", made, accepted)
		}
	})

	t.Run("another account's start is never read as one kept for no account", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.dropCreate = true
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, b := hostedTestBackendAt(t, f.server.URL, f.signIn("bob"), state)
		if _, err := w.call("agents.create", map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-x"}); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		var kept []string
		_ = b.state.read(func(file *appStateFile) {
			for key := range file.HostedCreates {
				kept = append(kept, key)
			}
		})
		if len(kept) != 1 || !strings.HasPrefix(kept[0], hostedTestOrg+"/") {
			t.Fatalf("the lost start is kept as %v", kept)
		}
		// Another account's operation names the first account's start as an
		// earlier build would have kept it.
		b.factoryHub().hold(hostedTestOrg, f.bearer, time.Hour)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-x", "operation": strings.TrimPrefix(kept[0], hostedTestOrg+"/")}
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if commits, accepted := hostedTestCommits(f), hostedTestAccepted(f); commits != 2 || accepted != 1 {
			t.Fatalf("chats made = %d, turns = %d; want 2, 1", commits, accepted)
		}
	})

	t.Run("on a server that keeps keys, a made chat is never opened from the old record", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.features = []string{api.FeatureOrgHostedCreateKey}
		other := orgID('b') + "_" + hostedTestOrg
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy-keyed", appHostedCreate{Chat: other, ClientID: "draft-legacy-keyed", Started: time.Now().Add(-time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy-keyed"}
		_, err := w.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "a try of a start the earlier build made a chat for")
		ask["resend"] = true
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if made, commits, accepted := hostedTestMade(f), hostedTestCommits(f), hostedTestAccepted(f); made != 1 || commits != 1 || accepted != 1 {
			t.Fatalf("a chosen new start: creates sent = %d, chats = %d, turns = %d; want 1, 1, 1", made, commits, accepted)
		}
		for _, request := range f.requests() {
			if strings.Contains(request, orgID('b')) {
				t.Fatalf("the old record's chat was asked for: %s", request)
			}
		}
	})

	t.Run("on a server that has gained keys since, a lost create is held", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.features = []string{api.FeatureOrgHostedCreateKey}
		// The earlier build's create, sent before the server kept keys, made
		// the chat, and its answer was lost.
		f.madeIn, f.commits = hostedTestProject(""), 1
		state := filepath.Join(t.TempDir(), "app.json")
		hostedTestLegacyStart(t, state, "draft-legacy-gained", appHostedCreate{ClientID: "draft-legacy-gained", Started: time.Now().Add(-time.Minute)})
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-legacy-gained"}
		_, err := w.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "the upgraded app's retry")
		if made, commits := hostedTestMade(f), hostedTestCommits(f); made != 0 || commits != 1 {
			t.Fatalf("creates sent = %d, chats = %d; want 0, 1", made, commits)
		}
	})
}

// A KEY THE SERVER NEVER SAW ANSWERS NOTHING. A create sent before the server
// kept create keys made its chat and lost its answer; the server gains keys
// before the retry, which is held while the list shows a chat made since, and
// nothing is made until the person chooses to start a new chat. One that made
// nothing is sent under its key once the list shows none. A resend, sent under
// a key of its own, is asked of the list the same way before the start's own
// key goes, so its lost answer is never made again.
func TestAppHostedStartTriedWithoutItsKeyIsCheckedWhereTheServerKeepsKeys(t *testing.T) {
	t.Run("a lost create on a server that gains keys before the retry is held", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.dropCreate = true
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-gained"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		// The server is upgraded, and keeps create keys from now on.
		f.mu.Lock()
		f.dropCreate = false
		f.features = []string{api.FeatureOrgHostedCreateKey}
		f.mu.Unlock()
		again, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		_, err := again.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "a retry once the server keeps keys")
		if made, commits, accepted := hostedTestMade(f), hostedTestCommits(f), hostedTestAccepted(f); made != 1 || commits != 1 || accepted != 0 {
			t.Fatalf("creates sent = %d, chats = %d, turns = %d; want 1, 1, 0", made, commits, accepted)
		}
		ask["resend"] = true
		hostedTestCall[struct{ Agent hostedTestRow }](t, again, "agents.create", ask)
		if commits, accepted := hostedTestCommits(f), hostedTestAccepted(f); commits != 2 || accepted != 1 {
			t.Fatalf("a chosen new start: chats = %d, turns = %d; want 2, 1", commits, accepted)
		}
	})

	t.Run("one that made nothing is sent under its key once the list shows none", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.dropCreate = true
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-gained-none"}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		// That create never landed, and the server now keeps create keys.
		f.mu.Lock()
		f.madeIn, f.commits, f.seen = nil, 0, nil
		f.features = []string{api.FeatureOrgHostedCreateKey}
		f.mu.Unlock()
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		if !hostedTestListedBeforeMade(f) {
			t.Fatalf("the create was sent before the list was read: %v", f.requests())
		}
		// That try went under the start's key, so the server answers the next.
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask).Agent
		if got.ID != f.session+"_"+hostedTestOrg || hostedTestCommits(f) != 1 || hostedTestAccepted(f) != 1 {
			t.Fatalf("the try = %+v, chats = %d, turns = %d; want the made chat, 1, 1", got.Agent, hostedTestCommits(f), hostedTestAccepted(f))
		}
		for _, request := range f.requests() {
			if strings.HasPrefix(request, "POST ") && !strings.Contains(request, "operation=draft-gained-none") {
				t.Fatalf("the create went without its key: %s", request)
			}
		}
	})

	t.Run("a lost resend is asked of the list before the start's own key goes", func(t *testing.T) {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		f.features = []string{api.FeatureOrgHostedCreateKey}
		f.dropCreate = true
		state := filepath.Join(t.TempDir(), "app.json")
		w, _, _ := hostedTestBackendAt(t, f.server.URL, f.bearer, state)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-resent", "resend": true}
		if _, err := w.call("agents.create", ask); err == nil {
			t.Fatal("a create whose answer was lost succeeded")
		}
		f.mu.Lock()
		f.dropCreate = false
		f.mu.Unlock()
		delete(ask, "resend")
		_, err := w.call("agents.create", ask)
		hostedTestHeldUnconfirmed(t, err, "a retry of a lost resend")
		if commits := hostedTestCommits(f); commits != 1 {
			t.Fatalf("chats = %d, want 1", commits)
		}
	})
}

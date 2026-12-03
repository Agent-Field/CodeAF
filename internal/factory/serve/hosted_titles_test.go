package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/coder/websocket"
)

// titledList is the hosted list as a client reads it, with each row kept as raw fields so a test can tell a title that
// is absent from one that is empty.
type titledList struct {
	Sessions []map[string]json.RawMessage `json:"sessions"`
	Shared   []map[string]json.RawMessage `json:"shared"`
	Hosting  map[string]json.RawMessage   `json:"hosting"`
}

// titleOf says what a row's title is, and whether the row has the field at all.
func titleOf(t *testing.T, rows []map[string]json.RawMessage, chat string) (title string, present bool) {
	t.Helper()
	for _, row := range rows {
		var id string
		if json.Unmarshal(row["id"], &id) != nil || id != chat {
			continue
		}
		raw, present := row["title"]
		if present && json.Unmarshal(raw, &title) != nil {
			t.Fatalf("the title of %s is not a string: %s", chat, raw)
		}
		return title, present
	}
	t.Fatalf("no row for %s among %d rows", chat, len(rows))
	return "", false
}

// Contract S1, S2 and S4: every row of the hosted list, the caller's own and shared, carries the chat's title as a
// string when the chat has one and has no title field at all when it does not. Listing asks the chats' host for rows
// and for nothing else, so no chat is opened, started or woken to get a name.
func TestS1S2_ListRowsCarryTheTitleWhenThereIsOneAndNoFieldWhenThereIsNot(t *testing.T) {
	rg := newHostedRig(t)
	named := rg.create(t, "abir")
	unnamed := rg.create(t, "abir")
	sharedNamed := rg.create(t, "santosh")
	sharedUnnamed := rg.create(t, "santosh")
	hostedGrant(t, rg, "santosh", sharedNamed, "abir", "view")
	hostedGrant(t, rg, "santosh", sharedUnnamed, "abir", "view")
	rg.host.setTitle(named, "Fix the login redirect")
	rg.host.setTitle(sharedNamed, "Plan the Q3 launch")

	before := rg.host.count()
	var list titledList
	rg.do(t, "abir", http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &list)

	for _, tc := range []struct {
		rows  []map[string]json.RawMessage
		chat  string
		title string
	}{
		{list.Sessions, named, "Fix the login redirect"},
		{list.Sessions, unnamed, ""},
		{list.Shared, sharedNamed, "Plan the Q3 launch"},
		{list.Shared, sharedUnnamed, ""},
	} {
		got, present := titleOf(t, tc.rows, tc.chat)
		if present != (tc.title != "") || got != tc.title {
			t.Errorf("the row for %s has title %q (field present %v), want %q", tc.chat, got, present, tc.title)
		}
	}
	for _, id := range []string{named, unnamed, sharedNamed, sharedUnnamed} {
		if opened := rg.host.wireRequests(id); opened != 0 {
			t.Errorf("listing opened a wire to %s %d times, which would have started it", id, opened)
		}
	}
	for _, req := range rg.host.requests()[before:] {
		if req.method != http.MethodGet || req.path != "/v1/sessions" {
			t.Errorf("listing made the call %s %s to the chats' host, and only the list is allowed", req.method, req.path)
		}
	}
}

// Contract S3: a title that changes in the chat is what the list says on its next read, with the chat never reopened.
// The organization's server holds no copy of its own to go stale: it reads the chats' host, which keeps the title
// from the chat's own wire (internal/sessionhost, TestS3).
func TestS3_ARenamedChatIsListedUnderItsNewTitleOnTheNextRead(t *testing.T) {
	rg := newHostedRig(t)
	chat := rg.create(t, "abir")
	for _, title := range []string{"Untangle the billing job", "Untangle the billing job, then ship it"} {
		rg.host.setTitle(chat, title)
		var list titledList
		rg.do(t, "abir", http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &list)
		if got, _ := titleOf(t, list.Sessions, chat); got != title {
			t.Fatalf("after the chat was renamed %q the list says %q", title, got)
		}
	}
	if opened := rg.host.wireRequests(chat); opened != 0 {
		t.Fatalf("seeing the new title opened the chat %d times", opened)
	}
}

// Contract S4: a title is visible only to someone who can already read the chat. The operator may be shown a chat's
// metadata (whose it is, when it was used) without being let into it, and what a chat is about is part of it, so that
// row, and the single-chat read behind it, carry no title. Someone the chat is shared with, who can read it, sees it.
func TestS4_AnOperatorsMetadataRowNeverCarriesTheTitle(t *testing.T) {
	rg := newHostedRig(t)
	shared := rg.create(t, "santosh")
	hostedGrant(t, rg, "santosh", shared, "abir", "view")
	rg.setAccessPolicy(t, func(p *acl.Policy) {
		p.Defaults[store.SessionKind] = acl.KindDefault{Visibility: acl.Owner}
	})
	private := rg.create(t, "santosh")
	rg.host.setTitle(shared, "Read by the people it was shared with")
	rg.host.setTitle(private, "Read by nobody but santosh")

	var theirs titledList
	rg.do(t, "abir", http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &theirs)
	if got, present := titleOf(t, theirs.Shared, shared); !present || got != "Read by the people it was shared with" {
		t.Errorf("a person the chat is shared with reads title %q (present %v)", got, present)
	}
	for _, row := range theirs.Shared {
		var id string
		_ = json.Unmarshal(row["id"], &id)
		if id == private {
			t.Errorf("a chat that was not shared appeared in someone's list: %v", row)
		}
	}

	var operators titledList
	rg.do(t, "owner", http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &operators)
	var access string
	if json.Unmarshal(operators.Shared[0]["access"], &access) != nil || access != "operator" {
		t.Fatalf("the operator's row was not an operator row: %v", operators.Shared)
	}
	for _, row := range operators.Shared {
		if _, present := row["title"]; present {
			t.Errorf("the operator's metadata row carries a title: %v", row)
		}
	}
	var one map[string]json.RawMessage
	rg.do(t, "owner", http.MethodGet, hostedSessionsPath+"/"+private, -1, nil, http.StatusOK, &one)
	if _, present := one["title"]; present {
		t.Errorf("the operator's metadata read of one chat carries a title: %v", one)
	}
	// The same read by a person who may read the chat does.
	rg.do(t, "abir", http.MethodGet, hostedSessionsPath+"/"+shared, -1, nil, http.StatusOK, &one)
	var title string
	if json.Unmarshal(one["title"], &title) != nil || title != "Read by the people it was shared with" {
		t.Errorf("the single-chat read for someone the chat is shared with carries title %q", title)
	}
}

// hostedOwnerWire opens a chat's wire as an owner or a bot of the owner, with the hostile header a window might try, and
// answers the headers the chats' host was sent on that wire.
func hostedOwnerWire(t *testing.T, rg *hostedRig, secret, chat string) http.Header {
	t.Helper()
	srv := httptest.NewServer(rg.h)
	t.Cleanup(srv.Close)
	before := rg.host.count()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, wireURL(srv, chat), &websocket.DialOptions{HTTPHeader: http.Header{
		"Authorization":          {"Bearer " + secret},
		hostedWindowHeader:       {"mallory"},
		hostedWindowDeviceHeader: {"nothing"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	for _, req := range rg.host.requests()[before:] {
		if strings.HasSuffix(req.path, chat+"/wire") {
			return req.header
		}
	}
	t.Fatal("the chats' host was never sent a wire request")
	return nil
}

// Contract S5 and S6, as far as this server can show them (internal/sessionhost holds the hello itself, TestS5): the
// owner's wire is still the byte-for-byte proxy (TestC1_WireProxyCarriesFramesBothWays holds that), so what changes is
// only the name this server asks the chats' host to give the window: the person, with the window's own device word kept
// after it, and "<person>'s bot" with no device word for a bot. Nothing a window sends can choose the name.
func TestS5_AnOwnersWindowIsNamedByThePersonAndNotByWhatItSends(t *testing.T) {
	rg := newHostedRig(t)
	chat := rg.create(t, "abir")

	header := hostedOwnerWire(t, rg, rg.tokens["abir"], chat)
	if got := header.Get("X-Codeaf-Window"); got != "abir" {
		t.Errorf("the owner's window was named %q to the host, want %q", got, "abir")
	}
	if got := header.Get("X-Codeaf-Window-Device"); got != "own" {
		t.Errorf("the owner's window was sent with device %q, want it kept as its own computer", got)
	}
	// A message typed there is recorded as from the same verified handle.
	if got := header.Get(hostedAuthorHeader); got != "abir" {
		t.Errorf("the owner's messages were to be recorded as from %q, want the handle %q", got, "abir")
	}

	bot := rg.contractBot(t, "abir", "Run bot", "edit")
	header = hostedOwnerWire(t, rg, bot.Token, chat)
	if got := header.Get("X-Codeaf-Window"); got != "abir's bot" {
		t.Errorf("a bot's window was named %q to the host, want %q", got, "abir's bot")
	}
	if got := header.Get("X-Codeaf-Window-Device"); got != "" {
		t.Errorf("a bot's window was sent with device %q, and a bot has no computer", got)
	}
	if got := header.Get(hostedAuthorHeader); got != "abir's bot" {
		t.Errorf("a bot's messages were to be recorded as from %q, want %q", got, "abir's bot")
	}
}

// EVERY WIRE THIS SERVER OPENS FOR A PERSON NAMES ITS WINDOW AND THE SENDER OF
// ITS MESSAGES, whichever door opened it. A phone's owner wire is read frame
// by frame like a guest's, so it is dialed by the same function: it carries
// the person's handle as the window and as the sender, and says the device is
// their own. A guest's wire carries the guest's handle as both and no device
// word, because the name a guest's window is given is never the guest's to
// choose. Nothing either window sends can set any of the three.
func TestAFramedWireNamesItsWindowAndItsSender(t *testing.T) {
	rg := newHostedRig(t)
	chat := rg.create(t, "abir")
	hostedGrant(t, rg, "abir", chat, "santosh", "view")
	opened := recordGuestHostWires(rg)
	srv := httptest.NewServer(rg.h)
	defer srv.Close()
	wireHeader := func(who, query string) http.Header {
		t.Helper()
		before := rg.host.count()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, wireURL(srv, chat)+query, &websocket.DialOptions{HTTPHeader: http.Header{
			"Authorization":          {"Bearer " + rg.tokens[who]},
			hostedWindowHeader:       {"mallory"},
			hostedAuthorHeader:       {"mallory"},
			hostedWindowDeviceHeader: {"nothing"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		defer c.CloseNow()
		guestReceive(t, opened)
		for _, req := range rg.host.requests()[before:] {
			if strings.HasSuffix(req.path, chat+"/wire") {
				return req.header
			}
		}
		t.Fatalf("the chats' host was never sent %s's wire", who)
		return nil
	}
	for _, tc := range []struct {
		what, who, query, device string
	}{
		{"the owner's phone", "abir", "?phone_receipts=1", "own"},
		{"a guest", "santosh", "", ""},
	} {
		header := wireHeader(tc.who, tc.query)
		if got := header.Values(hostedWindowHeader); len(got) != 1 || got[0] != tc.who {
			t.Errorf("%s: the window was named %q to the host, want %q", tc.what, got, tc.who)
		}
		if got := header.Values(hostedAuthorHeader); len(got) != 1 || got[0] != tc.who {
			t.Errorf("%s: its messages were to be recorded as from %q, want %q", tc.what, got, tc.who)
		}
		if got := header.Get(hostedWindowDeviceHeader); got != tc.device {
			t.Errorf("%s: the window was sent with device %q, want %q", tc.what, got, tc.device)
		}
	}
}

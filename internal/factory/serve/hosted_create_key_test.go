package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// createKeyed sends one keyed create as who and answers its status and body.
func createKeyed(rg *hostedRig, ctx context.Context, who string, query url.Values) (int, struct {
	ID         string
	Workstream string
	Repeated   bool
}) {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, hostedSessionsPath+"?"+query.Encode(), nil)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+rg.tokens[who])
	w := httptest.NewRecorder()
	rg.h.ServeHTTP(w, r)
	var out struct {
		ID         string
		Workstream string
		Repeated   bool
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// hostCreates is how many chats the chats' host was asked to make.
func hostCreates(rg *hostedRig) int {
	made := 0
	for _, seen := range rg.host.requests() {
		if seen.method == http.MethodPost && seen.path == "/v1/sessions" {
			made++
		}
	}
	return made
}

// A HOSTED CHAT CREATE CAN BE SENT AGAIN. A create made under a key whose
// caller hung up before the answer still makes its chat, and the same key
// answers that chat again, marked as a repeat, however many times it is sent,
// at the same moment or later, and after a restart. The key is the caller's
// own and bound to what it asked for: the same key on another create is
// refused, another person's key makes their own chat, and a new key makes a
// new chat.
func TestHostedCreateUnderOneKeyMakesOneChat(t *testing.T) {
	rg := newHostedRig(t)
	checkout := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	ask := url.Values{"operation": {"op-1"}, "client_id": {"first-1"}, "workstream": {checkout.ID}}

	// The caller hangs up before any answer: the chat is made all the same.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	createKeyed(rg, gone, "abir", ask)
	if hostCreates(rg) != 1 {
		t.Fatalf("a create whose caller hung up asked the host %d times", hostCreates(rg))
	}
	status, again := createKeyed(rg, context.Background(), "abir", ask)
	if status != http.StatusOK || !again.Repeated || !hostedIDForm.MatchString(again.ID) || again.Workstream != checkout.ID {
		t.Fatalf("the retry = %d %+v, want the made chat as a repeat", status, again)
	}
	if hostCreates(rg) != 1 {
		t.Fatalf("the retry made another chat: %d creates", hostCreates(rg))
	}
	chat := again.ID

	t.Run("repeats at the same moment answer the same chat", func(t *testing.T) {
		var wg sync.WaitGroup
		ids := make([]string, 8)
		for i := range ids {
			wg.Go(func() {
				_, got := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {"op-2"}, "client_id": {"first-2"}})
				ids[i] = got.ID
			})
		}
		wg.Wait()
		for _, id := range ids {
			if id != ids[0] || !hostedIDForm.MatchString(id) {
				t.Fatalf("concurrent repeats answered %v", ids)
			}
		}
		if hostCreates(rg) != 2 {
			t.Fatalf("eight concurrent sends of one key made %d chats in all", hostCreates(rg)-1)
		}
	})

	t.Run("the same key on another create is refused", func(t *testing.T) {
		for _, changed := range []url.Values{
			{"operation": {"op-1"}, "client_id": {"first-other"}, "workstream": {checkout.ID}},
			{"operation": {"op-1"}, "client_id": {"first-1"}},
			{"operation": {"op-1"}, "client_id": {"first-1"}, "workstream": {checkout.ID}, "model": {"model-b"}},
		} {
			r := httptest.NewRequest(http.MethodPost, hostedSessionsPath+"?"+changed.Encode(), nil)
			r.RemoteAddr = "192.0.2.1:1234"
			r.Header.Set("Authorization", "Bearer "+rg.tokens["abir"])
			w := httptest.NewRecorder()
			rg.h.ServeHTTP(w, r)
			if w.Code != http.StatusConflict || errorOf(t, w.Body.Bytes()) != api.HostedCreateKeyReused {
				t.Fatalf("%v = %d %s", changed, w.Code, w.Body)
			}
		}
		if hostCreates(rg) != 2 {
			t.Fatalf("a refused key made a chat")
		}
	})

	t.Run("a key is its caller's own, and a new key is a new chat", func(t *testing.T) {
		_, theirs := createKeyed(rg, context.Background(), "mia", url.Values{"operation": {"op-1"}, "client_id": {"first-1"}})
		_, fresh := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {"op-3"}, "client_id": {"first-3"}, "workstream": {checkout.ID}})
		if theirs.ID == chat || fresh.ID == chat || theirs.ID == fresh.ID || theirs.Repeated || fresh.Repeated {
			t.Fatalf("another person's key = %+v, a new key = %+v, the first chat %s", theirs, fresh, chat)
		}
		if rg.host.ownerOf(theirs.ID) != "mia" {
			t.Fatalf("mia's key made a chat for %q", rg.host.ownerOf(theirs.ID))
		}
	})

	t.Run("keys outlast a restart", func(t *testing.T) {
		before := hostCreates(rg)
		rg.configure(t, func(*HostedConfig) {})
		_, got := createKeyed(rg, context.Background(), "abir", ask)
		if got.ID != chat || !got.Repeated || hostCreates(rg) != before {
			t.Fatalf("after a restart the key answered %+v with %d creates, want %s", got, hostCreates(rg)-before, chat)
		}
	})

	t.Run("a key whose chat was deleted makes a new one", func(t *testing.T) {
		rg.do(t, "abir", http.MethodDelete, hostedSessionsPath+"/"+chat, -1, nil, http.StatusNoContent, nil)
		status, got := createKeyed(rg, context.Background(), "abir", ask)
		if status != http.StatusCreated || got.ID == chat || got.Repeated {
			t.Fatalf("the key of a deleted chat = %d %+v", status, got)
		}
	})

	t.Run("a key that cannot be one is refused", func(t *testing.T) {
		status, _ := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {strings.Repeat("k", 201)}})
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("a 201-character key = %d", status)
		}
	})
}

// registeredChats is how many hosted chats the organization's registry holds.
func registeredChats(t *testing.T, rg *hostedRig) int {
	t.Helper()
	rows, err := rg.st.Resources(store.SessionKind)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, row := range rows {
		if hostedRegistration(row) {
			n++
		}
	}
	return n
}

// A KEYED REPEAT TELLS NO MORE THAN A READ OF THE CHAT. A chat made under a
// key that then read a canvas is answered to a repeat of that key only while
// the caller may still open that canvas, exactly as the chat's own read is:
// once the canvas is taken from them, the repeat is refused in the read's own
// words, the key keeps its chat, and no second chat is made. When the canvas
// is shared with them again, the repeat answers the chat as before.
func TestAKeyedCreateRepeatFollowsTheChatsReadRule(t *testing.T) {
	rg := newHostedRig(t)
	const source = "cv_0123456789abcdef01234567"
	keep := func(shares ...factory.Share) {
		t.Helper()
		keepCanvasRecord(t, rg, factory.OrgCanvas{ID: source, Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}, Shares: shares, CreatedBy: "abir", CreatedAt: rg.h.clock()})
	}
	keep(factory.Share{Kind: "person", ID: "santosh", Role: "view"})
	ask := url.Values{"operation": {"op-source"}, "client_id": {"first-source"}}
	status, made := createKeyed(rg, context.Background(), "santosh", ask)
	if status != http.StatusCreated || !hostedIDForm.MatchString(made.ID) {
		t.Fatalf("the keyed create = %d %+v", status, made)
	}
	if err := rg.st.KeepSessionCanvases(made.ID, []string{source}); err != nil {
		t.Fatal(err)
	}
	if status, again := createKeyed(rg, context.Background(), "santosh", ask); status != http.StatusOK || again.ID != made.ID || !again.Repeated {
		t.Fatalf("while the source is open the repeat = %d %+v, want the chat", status, again)
	}
	creates, chats := hostCreates(rg), registeredChats(t, rg)

	// abir takes the canvas from santosh.
	keep()
	read := rg.send("santosh", http.MethodGet, hostedSessionsPath+"/"+made.ID, nil, nil)
	if read.Code != http.StatusForbidden || errorOf(t, read.Body.Bytes()) != hostedSourceClosed {
		t.Fatalf("the scene needs a read the source rule refuses: %d %s", read.Code, read.Body)
	}
	refusal := func(body []byte) string {
		var out struct{ Error, Reason string }
		_ = json.Unmarshal(body, &out)
		return out.Error + "|" + out.Reason
	}
	for range 2 {
		repeat := rg.send("santosh", http.MethodPost, hostedSessionsPath+"?"+ask.Encode(), nil, nil)
		if repeat.Code != read.Code || refusal(repeat.Body.Bytes()) != refusal(read.Body.Bytes()) {
			t.Fatalf("the repeat = %d %s, want the read's own refusal %d %s", repeat.Code, repeat.Body, read.Code, read.Body)
		}
		if strings.Contains(repeat.Body.String(), made.ID) || strings.Contains(repeat.Body.String(), source) {
			t.Fatalf("the refused repeat names the chat or its source: %s", repeat.Body)
		}
	}
	if hostCreates(rg) != creates || registeredChats(t, rg) != chats {
		t.Fatalf("a refused repeat made a chat: %d host creates, %d registered (were %d, %d)", hostCreates(rg), registeredChats(t, rg), creates, chats)
	}

	// The canvas is shared with santosh again: the key still answers its chat.
	keep(factory.Share{Kind: "person", ID: "santosh", Role: "view"})
	if status, again := createKeyed(rg, context.Background(), "santosh", ask); status != http.StatusOK || again.ID != made.ID || !again.Repeated {
		t.Fatalf("with the source open again the repeat = %d %+v, want the chat", status, again)
	}
	if hostCreates(rg) != creates || registeredChats(t, rg) != chats {
		t.Fatal("the repeat made a chat")
	}
}

// hostCreatesOf is how many times the chats' host was asked to make chat id,
// and lastHostCreate the id it was last asked to make.
func hostCreatesOf(rg *hostedRig, id string) int {
	made := 0
	for _, seen := range rg.host.requests() {
		if seen.method == http.MethodPost && seen.path == "/v1/sessions" && jsonField([]byte(seen.body), "id") == id {
			made++
		}
	}
	return made
}

func lastHostCreate(rg *hostedRig) string {
	last := ""
	for _, seen := range rg.host.requests() {
		if seen.method == http.MethodPost && seen.path == "/v1/sessions" {
			last = jsonField([]byte(seen.body), "id")
		}
	}
	return last
}

// A KEY IS KEPT BEFORE ITS CHAT IS MADE. A key that cannot be written makes
// nothing and says so. A create cut short after the chats' host was asked,
// whether the mark that its chat is made could not be written, or the host's
// answer was lost, leaves the key naming that one chat: after a restart a
// repeat answers it, filed where it was asked, and the host was asked to make
// it once. A chat the host refused outright is made on the next try under the
// same id. However the create ends, the key names one chat.
func TestAHostedCreateKeyIsKeptBeforeItsChatIsMade(t *testing.T) {
	rg := newHostedRig(t)
	checkout := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	// A directory where the keys' new file is written makes every write of
	// the keys fail, as a full or read-only disk does.
	blocked := rg.file(hostedCreateKeyFile) + ".tmp"
	obstruct := func(on bool) {
		t.Helper()
		var err error
		if on {
			err = os.MkdirAll(blocked, 0o700)
		} else {
			err = os.RemoveAll(blocked)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	onCreate := func(hook func(string) int) {
		rg.host.mu.Lock()
		defer rg.host.mu.Unlock()
		rg.host.onCreate = hook
	}
	restart := func() {
		t.Helper()
		rg.configure(t, func(*HostedConfig) {})
	}

	t.Run("a key that cannot be kept makes nothing", func(t *testing.T) {
		ask := url.Values{"operation": {"op-unkept"}, "client_id": {"first-unkept"}}
		before, chats := hostCreates(rg), registeredChats(t, rg)
		obstruct(true)
		w := rg.send("abir", http.MethodPost, hostedSessionsPath+"?"+ask.Encode(), nil, nil)
		obstruct(false)
		if w.Code != http.StatusInternalServerError || errorOf(t, w.Body.Bytes()) != hostedNotStarted {
			t.Fatalf("a create whose key cannot be kept = %d %s", w.Code, w.Body)
		}
		if hostCreates(rg) != before || registeredChats(t, rg) != chats {
			t.Fatalf("a create whose key cannot be kept made a chat: %d host creates, %d registered", hostCreates(rg)-before, registeredChats(t, rg)-chats)
		}
		status, made := createKeyed(rg, context.Background(), "abir", ask)
		if status != http.StatusCreated {
			t.Fatalf("the next try = %d %+v", status, made)
		}
		if status, again := createKeyed(rg, context.Background(), "abir", ask); status != http.StatusOK || again.ID != made.ID || !again.Repeated {
			t.Fatalf("its repeat = %d %+v, want %s", status, again, made.ID)
		}
		if hostCreates(rg) != before+1 {
			t.Fatalf("the key made %d chats", hostCreates(rg)-before)
		}
	})

	t.Run("a chat whose key could not be marked made is the key's chat after a restart", func(t *testing.T) {
		ask := url.Values{"operation": {"op-unmarked"}, "client_id": {"first-unmarked"}, "workstream": {checkout.ID}}
		before := hostCreates(rg)
		onCreate(func(string) int { obstruct(true); return 0 })
		status, made := createKeyed(rg, context.Background(), "abir", ask)
		onCreate(nil)
		if status != http.StatusCreated || !hostedIDForm.MatchString(made.ID) {
			t.Fatalf("the create = %d %+v", status, made)
		}
		// The server stops before the mark is ever written.
		restart()
		status, again := createKeyed(rg, context.Background(), "abir", ask)
		obstruct(false)
		if status != http.StatusOK || again.ID != made.ID || !again.Repeated || again.Workstream != checkout.ID {
			t.Fatalf("after a restart the key answered %d %+v, want %s in %s", status, again, made.ID, checkout.ID)
		}
		if hostCreates(rg) != before+1 || hostCreatesOf(rg, made.ID) != 1 {
			t.Fatalf("the key asked the host for %d chats (%d of its own)", hostCreates(rg)-before, hostCreatesOf(rg, made.ID))
		}
	})

	t.Run("a chat whose answer was lost is the key's chat after a restart", func(t *testing.T) {
		ask := url.Values{"operation": {"op-lost"}, "client_id": {"first-lost"}, "workstream": {checkout.ID}}
		before, chats := hostCreates(rg), registeredChats(t, rg)
		onCreate(func(string) int { return hostDropsAnswer })
		w := rg.send("abir", http.MethodPost, hostedSessionsPath+"?"+ask.Encode(), nil, nil)
		onCreate(nil)
		if w.Code != http.StatusBadGateway {
			t.Fatalf("a create whose answer was lost = %d %s", w.Code, w.Body)
		}
		chosen := lastHostCreate(rg)
		restart()
		status, again := createKeyed(rg, context.Background(), "abir", ask)
		if status != http.StatusOK || again.ID != chosen || !again.Repeated || again.Workstream != checkout.ID {
			t.Fatalf("after a restart the key answered %d %+v, want %s in %s", status, again, chosen, checkout.ID)
		}
		if hostCreates(rg) != before+1 || hostCreatesOf(rg, chosen) != 1 || registeredChats(t, rg) != chats+1 {
			t.Fatalf("the key asked the host for %d chats and registered %d", hostCreates(rg)-before, registeredChats(t, rg)-chats)
		}
		var list struct {
			Sessions []struct{ ID, Workstream string }
		}
		rg.do(t, "abir", http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &list)
		if !slices.ContainsFunc(list.Sessions, func(row struct{ ID, Workstream string }) bool {
			return row.ID == chosen && row.Workstream == checkout.ID
		}) {
			t.Fatalf("the recovered chat is not listed in its project: %+v", list.Sessions)
		}
	})

	t.Run("a chat the host refused is made under the same id on the next try", func(t *testing.T) {
		ask := url.Values{"operation": {"op-refused"}, "client_id": {"first-refused"}}
		onCreate(func(string) int { return http.StatusServiceUnavailable })
		w := rg.send("abir", http.MethodPost, hostedSessionsPath+"?"+ask.Encode(), nil, nil)
		onCreate(nil)
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("a refused create = %d %s", w.Code, w.Body)
		}
		chosen := lastHostCreate(rg)
		restart()
		status, made := createKeyed(rg, context.Background(), "abir", ask)
		if status != http.StatusCreated || made.ID != chosen || rg.host.ownerOf(chosen) != "abir" {
			t.Fatalf("the next try = %d %+v, want %s made", status, made, chosen)
		}
		if status, again := createKeyed(rg, context.Background(), "abir", ask); status != http.StatusOK || again.ID != chosen || !again.Repeated {
			t.Fatalf("its repeat = %d %+v", status, again)
		}
	})

	t.Run("a chat registered by a server that stopped before asking the host is made under its id", func(t *testing.T) {
		ask := url.Values{"operation": {"op-stopped"}, "client_id": {"first-stopped"}}
		onCreate(func(string) int { return http.StatusServiceUnavailable })
		rg.send("abir", http.MethodPost, hostedSessionsPath+"?"+ask.Encode(), nil, nil)
		onCreate(nil)
		chosen := lastHostCreate(rg)
		// What a server that stopped between registering the chat and asking
		// the host leaves: the key's pending row and the registration.
		if err := rg.st.BackfillResource(hostedResourceRow(chosen, "abir", acl.Principal{Kind: "person", ID: "abir"}, acl.Private, rg.h.clock())); err != nil {
			t.Fatal(err)
		}
		restart()
		chats := registeredChats(t, rg)
		status, made := createKeyed(rg, context.Background(), "abir", ask)
		if status != http.StatusCreated || made.ID != chosen || rg.host.ownerOf(chosen) != "abir" || registeredChats(t, rg) != chats {
			t.Fatalf("the next try = %d %+v, want %s made on its one registration", status, made, chosen)
		}
	})
}

// AN UNKEYED CREATE NEVER READS THE KEYS. Keyed creates load, prune and write
// the keys under the keys' own lock, and an unkeyed create does not take that
// lock, so it must not look at them at all: a map read and written at once can
// end the server. Run under the race detector, ordinary and keyed creates sent
// together, each time right after a restart (when the first keyed create loads
// the keys), all complete, each ordinary create makes its own chat, and each
// key's sends answer one chat.
func TestOrdinaryAndKeyedCreatesAtOnceLeaveTheKeysToKeyedCreates(t *testing.T) {
	rg := newHostedRig(t)
	for round := range 12 {
		rg.configure(t, func(*HostedConfig) {})
		before := hostCreates(rg)
		const ordinary, keysSent, sendsPerKey = 6, 3, 2
		plain := make([]int, ordinary)
		plainIDs := make([]string, ordinary)
		keyed := make([][]string, keysSent)
		for k := range keyed {
			keyed[k] = make([]string, sendsPerKey)
		}
		var wg sync.WaitGroup
		for i := range ordinary {
			wg.Go(func() {
				status, got := createKeyed(rg, context.Background(), "abir", url.Values{})
				plain[i], plainIDs[i] = status, got.ID
			})
		}
		for k := range keysSent {
			for s := range sendsPerKey {
				wg.Go(func() {
					op := "race-" + strconv.Itoa(round) + "-" + strconv.Itoa(k)
					_, got := createKeyed(rg, context.Background(), "abir", url.Values{"operation": {op}, "client_id": {op}})
					keyed[k][s] = got.ID
				})
			}
		}
		wg.Wait()
		seen := map[string]bool{}
		for i, status := range plain {
			if status != http.StatusCreated || !hostedIDForm.MatchString(plainIDs[i]) || seen[plainIDs[i]] {
				t.Fatalf("round %d: ordinary creates answered %v %v", round, plain, plainIDs)
			}
			seen[plainIDs[i]] = true
		}
		for k, ids := range keyed {
			if !hostedIDForm.MatchString(ids[0]) || slices.ContainsFunc(ids, func(id string) bool { return id != ids[0] }) || seen[ids[0]] {
				t.Fatalf("round %d: key %d's sends answered %v", round, k, ids)
			}
			seen[ids[0]] = true
		}
		if made := hostCreates(rg) - before; made != ordinary+keysSent {
			t.Fatalf("round %d: the host was asked to make %d chats, want %d", round, made, ordinary+keysSent)
		}
	}
}

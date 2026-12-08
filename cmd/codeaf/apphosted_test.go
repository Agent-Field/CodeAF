package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/remote"
	"github.com/Agent-Field/codeaf/internal/session"
)

const hostedTestOrg = "factory_0123456789abcdef"

const hostedTestQuestion = "What should I do next?"

type hostedTestRow struct {
	appwire.Agent
	Hosted *struct {
		Org, Session, Owner, Role, Note string
		Verbs                           []string
	} `json:"hosted"`
}

type hostedTestServer struct {
	server  *httptest.Server
	bearer  string
	calls   chan remote.Frame
	closed  chan struct{}
	session string
	mu      sync.Mutex
	list    string
	status  int
	refusal string
	// reason is the "reason" the server's refusal carries, when it gives one.
	reason       string
	guest        string
	made         []string
	messageFiles bool
	seen         []string
	// queued is the welcome's list of what still waits on the chat's computer
	// (nil: an older session host that says nothing), history replaces the
	// transcript the wire answers, and conn is the open wire, for dropWire.
	queued  *[]string
	history []session.DisplayEntry
	conn    net.Conn
	// features is what GET /v1/features lists; nil is a server older than
	// the route. dropOnSend takes a message, records it in the transcript and
	// closes the wire before answering: a lost acknowledgement.
	features   []string
	dropOnSend bool
	// dropUnrecorded is dropOnSend with nothing in the transcript yet: the
	// message was taken and its turn has not shown it. refuseSend is the
	// chat's computer refusing the next message outright, in these words.
	// accepted counts the messages the chat's computer took.
	dropUnrecorded bool
	refuseSend     string
	accepted       int
	// createWorkstream is the project the create answers with (nil: the one
	// it was asked for, as a filing server answers). madeIn, once a chat is
	// made, is the project the list files it in (nil: the list is f.list).
	createWorkstream *string
	madeIn           *string
	// stored is where the chat is truly filed, which a wire that holds its
	// first message checks (nil: madeIn); a project the list hides from its
	// reader is stored here and listed as none. onWire runs as a wire opens,
	// after the window's last read of the list: a move made then is one the
	// window could not have seen.
	stored *string
	onWire func()
	// keys are the create keys the server has made a chat for, keyed lists
	// the create-key and first-turn words, dropCreate makes the chat and
	// hangs up before answering, and commits counts the chats made. dedupe
	// is a chat's computer that takes a client id once and shows each
	// message it took in its transcript.
	keys       map[string]bool
	dropCreate bool
	commits    int
	dedupe     bool
	// callers are the sign-ins the server takes and the account each names
	// (GET /v1/me); create keys are each account's own. bearer names "ann".
	callers map[string]string
	// onRequest runs as each request arrives, before it is answered: a sign-in
	// changed then is one the request itself was sent before.
	onRequest func(*http.Request)
	// onCreate runs once a create has made its chat and before its answer
	// goes: the chat is listed, and the window has not heard of it yet.
	onCreate func()
}

// signIn is another sign-in the server takes, for the account handle.
func (f *hostedTestServer) signIn(handle string) string {
	token := rand.Text()
	f.mu.Lock()
	f.callers[token] = handle
	f.mu.Unlock()
	return token
}

func hostedTestProject(project string) *string { return &project }

// dropWire closes the open conversation wire from the server's side, as a
// laptop's sleep or a lost network does.
func (f *hostedTestServer) dropWire() {
	f.mu.Lock()
	conn := f.conn
	f.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func newHostedTestServer(t *testing.T) *hostedTestServer {
	t.Helper()
	f := &hostedTestServer{
		bearer: rand.Text(), calls: make(chan remote.Frame, 64), closed: make(chan struct{}, 8),
		session: orgID('a'), list: `{"sessions":[]}`, made: acl.Verbs,
	}
	f.callers = map[string]string{f.bearer: "ann"}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, r.Method+" "+r.URL.RequestURI())
		list, status, refusal, guest, made := f.list, f.status, f.refusal, f.guest, f.made
		reason, onRequest := f.reason, f.onRequest
		bearers := slices.Collect(maps.Keys(f.callers))
		caller, signedIn := f.callers[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		f.mu.Unlock()
		if !signedIn || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("the organization did not receive its held sign-in in Authorization")
		}
		if onRequest != nil {
			onRequest(r)
		}
		body, _ := io.ReadAll(r.Body)
		for _, bearer := range bearers {
			if strings.Contains(r.URL.String(), bearer) || strings.Contains(string(body), bearer) {
				t.Error("the sign-in appeared outside Authorization")
			}
			for name, values := range r.Header {
				if name != "Authorization" && strings.Contains(strings.Join(values, " "), bearer) {
					t.Errorf("the sign-in appeared in the %s header", name)
				}
			}
		}
		if status != 0 {
			if status == http.StatusNotFound && refusal == "" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(status)
			said := map[string]string{"error": refusal}
			if reason != "" {
				said["reason"] = reason
			}
			_ = json.NewEncoder(w).Encode(said)
			return
		}
		switch r.URL.Path {
		case "/v1/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"handle": caller})
		case "/v1/features":
			f.mu.Lock()
			features := f.features
			f.mu.Unlock()
			if features == nil {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"features": features})
		case "/v1/hosted/sessions":
			if r.Method == http.MethodPost {
				f.mu.Lock()
				filed := r.URL.Query().Get("workstream")
				if f.createWorkstream != nil {
					filed = *f.createWorkstream
				}
				op := r.URL.Query().Get("operation")
				if op != "" {
					op = caller + " " + op
				}
				repeated := op != "" && f.keys[op]
				if repeated && f.madeIn != nil {
					filed = *f.madeIn
				} else {
					f.madeIn = &filed
					f.commits++
				}
				if op != "" {
					if f.keys == nil {
						f.keys = map[string]bool{}
					}
					f.keys[op] = true
				}
				drop, onCreate := f.dropCreate, f.onCreate
				f.onCreate = nil
				f.mu.Unlock()
				if onCreate != nil {
					onCreate()
				}
				if drop {
					// Made, and the answer lost on the way.
					conn, _, err := w.(http.Hijacker).Hijack()
					if err == nil {
						_ = conn.Close()
					}
					return
				}
				row := map[string]any{"id": f.session, "state": "running", "verbs": made}
				if filed != "" {
					row["workstream"] = filed
				}
				if repeated {
					row["repeated"] = true
				}
				_ = json.NewEncoder(w).Encode(row)
			} else {
				f.mu.Lock()
				madeIn := f.madeIn
				f.mu.Unlock()
				if madeIn != nil && list == `{"sessions":[]}` {
					row := map[string]any{"id": f.session, "state": "running", "verbs": made, "title": "Made chat", "created": time.Now().UTC().Format(time.RFC3339Nano)}
					if *madeIn != "" {
						row["workstream"] = *madeIn
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"sessions": []any{row}})
					return
				}
				_, _ = io.WriteString(w, list)
			}
		case "/v1/hosted/sessions/" + f.session + "/wire":
			f.mu.Lock()
			onWire := f.onWire
			f.mu.Unlock()
			if onWire != nil {
				onWire()
			}
			f.wire(t, w, r, guest)
		default:
			t.Errorf("unexpected organization request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *hostedTestServer) wire(t *testing.T, w http.ResponseWriter, r *http.Request, guest string) {
	socket, err := websocket.Accept(w, r, nil)
	if err != nil {
		t.Error(err)
		return
	}
	conn := websocket.NetConn(context.Background(), socket, websocket.MessageBinary)
	f.mu.Lock()
	f.conn = conn
	f.mu.Unlock()
	defer func() {
		_ = conn.Close()
		f.closed <- struct{}{}
	}()
	decoder, encoder := json.NewDecoder(conn), json.NewEncoder(conn)
	expect, held := r.URL.Query().Get("expect_project"), r.URL.Query().Has("expect_project")
	send := func(kind string, id uint64, value any, refusal string) {
		payload, _ := json.Marshal(value)
		_ = encoder.Encode(remote.Frame{Kind: kind, ID: id, Payload: payload, Error: refusal})
	}
	for {
		var frame remote.Frame
		if decoder.Decode(&frame) != nil {
			return
		}
		if strings.Contains(string(frame.Payload), f.bearer) {
			t.Error("the sign-in appeared on the conversation wire")
		}
		if frame.Kind == "hello" {
			f.calls <- frame
			users := 1
			f.mu.Lock()
			queued := f.queued
			f.mu.Unlock()
			send("welcome", 0, remote.Welcome{Version: remote.Version, Title: "Hosted chat", UserMessages: &users, OrgMessages: f.messageFiles, OrgMessageFiles: f.messageFiles, OrgQueued: queued}, "")
			continue
		}
		switch frame.Method {
		case remote.MethodTranscript:
			f.mu.Lock()
			history := f.history
			f.mu.Unlock()
			if history == nil {
				history = []session.DisplayEntry{{Role: "user", Text: "From this chat's history."}, {Role: "assistant", Text: "Its reply."}}
			}
			send("result", frame.ID, history, "")
		case remote.MethodQuestionWatch:
			send("result", frame.ID, nil, "")
			if guest != "" {
				q := &session.Question{Kind: session.QuestionAsk, ID: 4, Head: hostedTestQuestion}
				send("question", 0, remote.WireEvent(session.Event{Kind: session.EventQuestion, Question: q}), "")
			}
		case remote.MethodQuestionResolve:
			f.calls <- frame
			send("result", frame.ID, nil, guest)
		case remote.MethodSubmit, remote.MethodFollowUp:
			f.calls <- frame
			f.mu.Lock()
			if held {
				// The organization's server holds the first message to its
				// project and refuses it, unseen by the chat, once it moved.
				filed := ""
				if f.madeIn != nil {
					filed = *f.madeIn
				}
				if f.stored != nil {
					filed = *f.stored
				}
				held = false
				if filed != expect {
					held = true
					f.mu.Unlock()
					send("result", frame.ID, nil, api.HostedFirstTurnMoved)
					continue
				}
			}
			if f.dedupe {
				var args remote.SubmitArgs
				_ = json.Unmarshal(frame.Payload, &args)
				if hostedRecordHas(session.Record{Entries: f.history}, args.ClientID) {
					f.mu.Unlock()
					send("result", frame.ID, remote.StreamRef{Stream: frame.ID}, "")
					send("closed", frame.ID, nil, "")
					continue
				}
				f.history = append(f.history, session.DisplayEntry{Role: "user", Text: args.Text, Person: &session.PersonMark{ClientID: args.ClientID}})
			}
			drop, refuse := f.dropOnSend, f.refuseSend
			f.refuseSend = ""
			if drop {
				f.accepted++
				if !f.dropUnrecorded {
					var args remote.SubmitArgs
					_ = json.Unmarshal(frame.Payload, &args)
					f.history = []session.DisplayEntry{{Role: "user", Text: args.Text, Person: &session.PersonMark{ClientID: args.ClientID}}}
				}
			} else if refuse == "" && guest == "" {
				f.accepted++
			}
			f.mu.Unlock()
			if drop {
				return
			}
			if refuse != "" {
				send("result", frame.ID, nil, refuse)
				continue
			}
			if guest != "" {
				send("result", frame.ID, nil, guest)
				continue
			}
			send("result", frame.ID, remote.StreamRef{Stream: frame.ID}, "")
			send("closed", frame.ID, nil, "")
		case remote.MethodInterrupt, remote.MethodSetModel:
			f.calls <- frame
			send("result", frame.ID, nil, guest)
		default:
			send("result", frame.ID, nil, "")
		}
	}
}

func (f *hostedTestServer) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.seen)
}

func hostedTestHome(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("CODEAF_HOME", filepath.Join(root, "state"))
	t.Setenv(config.ProfileDirEnv, filepath.Join(root, "profile"))
}

func hostedTestBackend(t *testing.T, base, token string) (*actionWire, *appRecorder) {
	t.Helper()
	w, out, _ := hostedTestBackendAt(t, base, token, "")
	return w, out
}

// hostedTestBackendAt is hostedTestBackend keeping its app file at state, so
// a second backend on the same file is the same app after a restart; "" is a
// file of its own.
func hostedTestBackendAt(t *testing.T, base, token, state string) (*actionWire, *appRecorder, *appBackend) {
	t.Helper()
	out := newAppRecorder()
	b := newFakeBackend(out, func(appOpenAsk) (*appConn, error) {
		t.Error("hosted chat reached the local opener")
		return nil, errors.New("unexpected local open")
	})
	if state != "" {
		b.state = &appState{path: state}
	}
	t.Cleanup(func() {
		_ = b.Close()
		if token == "" {
			return
		}
		out.mu.Lock()
		defer out.mu.Unlock()
		for i, data := range out.data {
			body, err := json.Marshal(data)
			if err != nil {
				t.Error(err)
			}
			if strings.Contains(string(body), token) {
				t.Errorf("the sign-in appeared in the %s event", out.events[i])
			}
		}
	})
	b.mint = func(string, ...func(string) error) (string, error) {
		t.Error("hosted chat reached the local mint")
		return "", errors.New("unexpected local mint")
	}
	h := b.factoryHub()
	h.mu.Lock()
	h.rows = []appFactoryRow{{ID: hostedTestOrg, URL: base, Mode: "team"}}
	h.loaded = true
	h.mu.Unlock()
	if token != "" {
		h.hold(hostedTestOrg, token, time.Hour)
	}
	return newActionWire(t, b), out, b
}

func hostedTestCall[T any](t *testing.T, w *actionWire, method string, input any) T {
	t.Helper()
	raw, err := w.call(method, input)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return result
}

func hostedTestPlaces(t *testing.T) map[string]bool {
	t.Helper()
	tree := map[string]bool{}
	err := filepath.WalkDir(session.PlacesRoot(), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		tree[path] = d.IsDir()
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return tree
}

func hostedTestNext[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not see the expected wire action")
		var zero T
		return zero
	}
}

func TestAppHostedV1CreateOnOrganizationServer(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	// A policy whose owner role cannot steer: the chat just made shows what the server said.
	f.made = []string{"view", "comment", "run", "answer"}
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	places := hostedTestPlaces(t)
	workspace := filepath.Join(t.TempDir(), "untouched")
	const first = "The first message for this organization."
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]string{
		"org": hostedTestOrg, "workspace": workspace, "text": first,
	}).Agent
	if got.ID != f.session+"_"+hostedTestOrg || got.Hosted == nil || got.Hosted.Org != hostedTestOrg || got.Workspace != "" {
		t.Fatalf("hosted create = %+v, hosted = %+v", got.Agent, got.Hosted)
	}
	if !slices.Equal(got.Hosted.Verbs, f.made) {
		t.Fatalf("created chat verbs = %v, the server said %v", got.Hosted.Verbs, f.made)
	}
	if !slices.Contains(w.hello, "agents.hosted") {
		t.Fatal("the app did not advertise hosted chats")
	}
	// Each further door of a hosted chat is its own word, by which the desk
	// offers files, attachments, a queued message, a model choice, delete, a
	// chat started in a project and a start held to its account.
	for _, word := range []string{"agents.hosted_files", "agents.hosted.attachments", "agents.hosted.queue", "agents.hosted.models", "agents.hosted.delete", "agents.hosted.project", "agents.hosted.caller", "org_chat_payer", "org_coding_chat_project"} {
		if !slices.Contains(w.hello, word) {
			t.Fatalf("the app did not advertise %s: %v", word, w.hello)
		}
	}
	var hello remote.Hello
	frame := hostedTestNext(t, f.calls)
	if frame.Kind != "hello" || json.Unmarshal(frame.Payload, &hello) != nil || hello.Launch == nil || !hello.Launch.Interactive || hello.Workspace != "" {
		t.Fatal("the hosted wire did not receive the desktop launch")
	}
	var submit remote.SubmitArgs
	frame = hostedTestNext(t, f.calls)
	if frame.Method != remote.MethodSubmit || json.Unmarshal(frame.Payload, &submit) != nil || submit.Text != first {
		t.Fatal("the server conversation did not receive the first message")
	}
	local := hostedTestCall[appwire.AgentsResult](t, w, "agents.list", struct{}{})
	if len(local.Agents) != 0 || !reflect.DeepEqual(places, hostedTestPlaces(t)) {
		t.Fatal("creating a hosted chat changed the local inventory or places")
	}
	if _, err := os.Stat(workspace); !os.IsNotExist(err) {
		t.Fatalf("the local workspace was touched: %v", err)
	}
	// The server's features say whether it keeps create keys and holds a first
	// message to its project; this one is older than the route and does neither.
	if want := []string{"GET /v1/features", "POST /v1/hosted/sessions", "GET /v1/hosted/sessions/" + f.session + "/wire"}; !slices.Equal(want, f.requests()) {
		t.Fatalf("requests = %v, want %v", f.requests(), want)
	}
}

func TestAppHostedModelChoice(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.list = `{"sessions":[],"hosting":{"default_model":"example/default","models":["example/default","example/second"]}}`
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]string{
		"org": hostedTestOrg, "model": "example/second",
	}).Agent
	if requests := f.requests(); len(requests) < 2 || requests[1] != "POST /v1/hosted/sessions?model=example%2Fsecond" {
		t.Fatalf("initial model did not reach the organization: %v", requests)
	}
	hostedTestNext(t, f.calls) // hello
	if _, err := w.call("agents.set_model", map[string]string{"id": got.ID, "model": "example/disabled"}); err == nil {
		t.Fatal("a model outside the org list was accepted")
	}
	got = hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.set_model", map[string]string{
		"id": got.ID, "model": "example/default",
	}).Agent
	frame := hostedTestNext(t, f.calls)
	var model string
	if got.Model != "example/default" || frame.Method != remote.MethodSetModel ||
		json.Unmarshal(frame.Payload, &model) != nil || model != got.Model {
		t.Fatalf("set model returned %q, sent %s %s", got.Model, frame.Method, frame.Payload)
	}
}

func TestAppHostedV2ListOnlyOwnAndShared(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.list = `{"sessions":[
		{"id":"` + orgID('a') + `","state":"running","last_active":7,"verbs":["view","comment","edit"]},
		{"id":"` + orgID('b') + `","state":"stopped","created":6},
		{"id":"bad","state":"running"}
	],"shared":[
		{"id":"` + orgID('c') + `","state":"running","last_active":8,"access":"shared","role":"edit","owner":"noor","verbs":["view","run"],"title":"Fix the login redirect"},
		{"id":"` + orgID('d') + `","state":"running","last_active":9,"access":"operator"}
	],"hosting":{"local_sessions":true}}`
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	type listed struct{ Agents []hostedTestRow }
	got := hostedTestCall[listed](t, w, "agents.hosted_list", map[string]string{"org": hostedTestOrg}).Agents
	if len(got) != 3 {
		t.Fatalf("listed %d chats, want three", len(got))
	}
	for i, session := range []string{orgID('c'), orgID('a'), orgID('b')} {
		// A chat shared with me arrives with the title its server sent, so a list names it before it is opened.
		want := ""
		if i == 0 {
			want = "Fix the login redirect"
		}
		if got[i].Hosted == nil || got[i].Hosted.Session != session || got[i].Title != want {
			t.Fatalf("row %d = %+v", i, got[i])
		}
	}
	// The verbs are the server's own words. This organization's policy gives its edit role run
	// and not steer or answer, and holds back everything but three verbs from the owner, which
	// the default roles would not have done.
	shared := got[0].Hosted
	if shared.Owner != "noor" || shared.Role != "edit" || !slices.Equal(shared.Verbs, []string{"view", "run"}) {
		t.Fatalf("shared access = %+v", shared)
	}
	if got[1].State != "idle" || got[2].State != "stopped" || !slices.Equal(got[1].Hosted.Verbs, []string{"view", "comment", "edit"}) {
		t.Fatalf("owner rows = %+v, %+v", got[1], got[2])
	}
	// A row with no verbs is view only, for another person's chat and for the person's own.
	if !slices.Equal(got[2].Hosted.Verbs, []string{"view"}) {
		t.Fatalf("own row with no verbs = %+v", got[2].Hosted)
	}
	for name, list := range map[string]string{
		"a role name the program has never heard of": `{"shared":[{"id":"` + orgID('c') + `","access":"shared","role":"new-role"}]}`,
		"a familiar role name and no verbs":          `{"shared":[{"id":"` + orgID('c') + `","access":"shared","role":"edit"}]}`,
		"verbs that name nothing it knows":           `{"shared":[{"id":"` + orgID('c') + `","access":"shared","verbs":["bogus"]}]}`,
		"verbs empty":                                `{"sessions":[{"id":"` + orgID('c') + `","verbs":[]}]}`,
	} {
		f.mu.Lock()
		f.list = list
		f.mu.Unlock()
		got = hostedTestCall[listed](t, w, "agents.hosted_list", map[string]string{"org": hostedTestOrg}).Agents
		if len(got) != 1 || got[0].Hosted == nil || !slices.Equal(got[0].Hosted.Verbs, []string{"view"}) {
			t.Fatalf("%s: rows = %+v", name, got)
		}
	}
	// Verbs come back once each, in the fixed order, and only the ones the program knows.
	f.mu.Lock()
	f.list = `{"shared":[{"id":"` + orgID('c') + `","access":"shared","verbs":["steer","view","bogus","view","answer"]}]}`
	f.mu.Unlock()
	got = hostedTestCall[listed](t, w, "agents.hosted_list", map[string]string{"org": hostedTestOrg}).Agents
	if len(got) != 1 || got[0].Hosted == nil || !slices.Equal(got[0].Hosted.Verbs, []string{"view", "steer", "answer"}) {
		t.Fatalf("messy verbs rows = %+v", got)
	}
	f.mu.Lock()
	f.list = ""
	f.mu.Unlock()
	got = hostedTestCall[listed](t, w, "agents.hosted_list", map[string]string{"org": hostedTestOrg}).Agents
	if got == nil || len(got) != 0 {
		t.Fatalf("empty list = %#v", got)
	}
}

func TestAppHostedV3ReopenHistoryAndDetach(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	// The server says its owner holds every verb here. Without that word the chat would read view only.
	held, _ := json.Marshal(acl.Verbs)
	f.list = `{"sessions":[{"id":"` + f.session + `","state":"running","verbs":` + string(held) + `}]}`
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	p := map[string]string{"id": f.session + "_" + hostedTestOrg}
	places := hostedTestPlaces(t)
	for i := 0; i < 2; i++ {
		got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.open", p).Agent
		if got.ID != p["id"] || got.Title != "Hosted chat" || got.Hosted == nil || !slices.Equal(got.Hosted.Verbs, acl.Verbs) {
			t.Fatalf("opened chat = %+v, hosted = %+v", got.Agent, got.Hosted)
		}
		page := hostedTestCall[appwire.EntriesResult](t, w, "agents.entries", p)
		if len(page.Entries) != 2 || page.Entries[0].Text != "From this chat's history." || page.Entries[1].Text != "Its reply." {
			t.Fatalf("hosted history = %+v", page)
		}
		older := hostedTestCall[appwire.EntriesResult](t, w, "agents.entries", map[string]any{
			"id": p["id"], "before": page.Entries[1].ID, "limit": 1,
		})
		if len(older.Entries) != 1 || older.More || older.Entries[0].ID != page.Entries[0].ID {
			t.Fatalf("older hosted history = %+v", older)
		}
		_, err := w.call("agents.rename", map[string]string{"id": p["id"], "title": "A local title"})
		if err == nil || err.Message != "That is not available for a chat on "+orgHostName(f.server.URL)+"." {
			t.Fatalf("local action on hosted chat = %v", err)
		}
		_ = hostedTestCall[appwire.Empty](t, w, "agents.close", p)
		hostedTestNext(t, f.closed)
		hello := hostedTestNext(t, f.calls)
		if hello.Kind != "hello" {
			t.Fatalf("attach %d sent %q", i, hello.Kind)
		}
	}
	upgrades := 0
	for _, request := range f.requests() {
		if !strings.HasPrefix(request, "GET ") {
			t.Fatalf("open and close sent %s", request)
		}
		if strings.HasSuffix(request, "/wire") {
			upgrades++
		}
	}
	if upgrades != 2 || len(f.calls) != 0 || !reflect.DeepEqual(places, hostedTestPlaces(t)) {
		t.Fatal("reopen and detach did not stay on the two organization wires")
	}
}

func TestAppHostedV5GuestVerbsAndExactRefusal(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	const sentence = "You can read this chat but not send a message."
	f.guest = sentence
	f.list = `{"shared":[{"id":"` + f.session + `","access":"shared","owner":"noor","role":"view","verbs":["view"]}]}`
	w, out := hostedTestBackend(t, f.server.URL, f.bearer)
	p := map[string]string{"id": f.session + "_" + hostedTestOrg, "text": "A guest's message."}
	rows := hostedTestCall[appwire.AgentsResult](t, w, "agents.hosted_list", map[string]string{"org": hostedTestOrg}).Agents
	if len(rows) != 1 || rows[0].Hosted == nil || !slices.Equal(rows[0].Hosted.Verbs, []string{"view"}) {
		t.Fatalf("view role in list = %+v", rows)
	}
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.open", p).Agent
	if got.Hosted == nil || !slices.Equal(got.Hosted.Verbs, []string{"view"}) {
		t.Fatalf("view role = %+v", got.Hosted)
	}
	_, err := w.call("agents.send", p)
	if err == nil || err.Message != sentence {
		t.Fatalf("guest send = %v, want %q", err, sentence)
	}
	_ = hostedTestNext(t, f.calls)
	if frame := hostedTestNext(t, f.calls); frame.Method != remote.MethodSubmit {
		t.Fatalf("the guest's send did not reach the server: %s", frame.Method)
	}
	_, err = w.call("agents.stop", p)
	if err == nil || err.Message != sentence {
		t.Fatalf("guest stop = %v, want %q", err, sentence)
	}
	_ = hostedTestNext(t, f.calls)
	out.waitFor(t, 5*time.Second, func(name string, data any) bool {
		return name == appwire.EventAskOpened && data.(appwire.AskOpened).Ask.Title == hostedTestQuestion
	})
	asks := hostedTestCall[appwire.AsksResult](t, w, "asks.list", map[string]string{"agent": got.ID}).Asks
	if len(asks) != 1 || asks[0].Title != hostedTestQuestion {
		t.Fatalf("guest asks = %+v", asks)
	}
	_, err = w.call("asks.answer", map[string]string{"agent": got.ID, "id": asks[0].ID, "text": "Continue."})
	if err == nil || err.Message != sentence {
		t.Fatalf("guest answer = %v, want %q", err, sentence)
	}
	if frame := hostedTestNext(t, f.calls); frame.Method != remote.MethodQuestionResolve {
		t.Fatalf("the guest's answer did not reach the server: %s", frame.Method)
	}
}

func TestAppHostedV6FailuresNeverRunLocally(t *testing.T) {
	for _, name := range []string{"unreachable", "signed out", "revoked", "forbidden", "refused", "attachments"} {
		t.Run(name, func(t *testing.T) {
			hostedTestHome(t)
			f := newHostedTestServer(t)
			token, host := f.bearer, orgHostName(f.server.URL)
			params := map[string]any{"org": hostedTestOrg, "text": "Run on the server."}
			code, words := appwire.CodeSignedOut, "Sign in to "+host+" first."
			switch name {
			case "unreachable":
				f.server.Close()
				code, words = appwire.CodeUnreachable, host+" is unreachable."
			case "signed out":
				token = ""
			case "revoked":
				f.status, f.refusal = http.StatusUnauthorized, "This sign-in has expired."
			case "forbidden":
				f.status = http.StatusForbidden
			case "refused":
				f.status = http.StatusConflict
				f.refusal = "This chat cannot start. " + f.bearer
				code, words = appwire.CodeConflict, "This chat cannot start."
			case "attachments":
				params["attachments"] = []map[string]string{{"kind": "file", "path": filepath.Join(t.TempDir(), "untouched")}}
				code, words = appwire.CodeBadParams, "Could not read the selected file."
			}
			w, _ := hostedTestBackend(t, f.server.URL, token)
			places := hostedTestPlaces(t)
			_, err := w.call("agents.create", params)
			if err == nil || err.Code != code || err.Message != words || strings.Contains(err.Message, f.bearer) {
				t.Fatalf("error = %v, want %s and %q", err, code, words)
			}
			if name == "attachments" && len(f.requests()) != 0 {
				t.Fatal("an attachment reached the organization before refusal")
			}
			local := hostedTestCall[appwire.AgentsResult](t, w, "agents.list", struct{}{})
			if len(local.Agents) != 0 || !reflect.DeepEqual(places, hostedTestPlaces(t)) {
				t.Fatal("a refused hosted chat changed local places")
			}
		})
	}
}

// A CLOSED CHAT'S REFUSAL REACHES THE WINDOW IN THE SERVER'S OWN WORDS. The
// server answers a chat's owner 403 with a reason and a sentence when the chat
// read a canvas they can no longer open. The app turned every 403 into "Sign
// in to <host> first.", which sends a signed-in person to do something that
// changes nothing. That one refusal is passed through, with its reason as the
// error's detail. A missing or ended sign-in (401), and a 403 that carries no
// such reason, keep the sign-in wording.
func TestAppHostedAClosedChatsRefusalReachesTheWindowInTheServersWords(t *testing.T) {
	const closed = "This chat read a canvas you can no longer open, so its conversation and files are closed to you. " +
		"Ask for access to that canvas to open the chat again. You can still see and remove who the chat is shared with, or delete it."
	for _, tc := range []struct {
		name            string
		status          int
		refusal, reason string
		code            string
		passed          bool
	}{
		{name: "a closed chat", status: http.StatusForbidden, refusal: closed, reason: api.ReasonSourceUnavailable, code: appwire.CodeForbidden, passed: true},
		{name: "a 403 with another reason", status: http.StatusForbidden, refusal: "You are not a member of this organization.", reason: "not_allowed", code: appwire.CodeSignedOut},
		{name: "a 403 with no reason", status: http.StatusForbidden, refusal: closed, code: appwire.CodeSignedOut},
		{name: "the reason with no sentence", status: http.StatusForbidden, reason: api.ReasonSourceUnavailable, code: appwire.CodeSignedOut},
		{name: "an ended sign-in", status: http.StatusUnauthorized, refusal: "This sign-in has expired.", reason: api.ReasonSourceUnavailable, code: appwire.CodeSignedOut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostedTestHome(t)
			f := newHostedTestServer(t)
			host := orgHostName(f.server.URL)
			w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
			f.status, f.refusal, f.reason = tc.status, tc.refusal+" "+f.bearer, tc.reason
			if tc.refusal == "" {
				f.refusal = ""
			}
			// Opening the chat dials its wire, the door a closed chat refuses.
			_, err := w.call("agents.open", map[string]string{"id": f.session + "_" + hostedTestOrg})
			if err == nil || err.Code != tc.code || strings.Contains(err.Message, f.bearer) {
				t.Fatalf("opening the chat answered %v, want %s and no sign-in in its words", err, tc.code)
			}
			if !tc.passed {
				if err.Message != "Sign in to "+host+" first." {
					t.Fatalf("the window read %q, want the sign-in sentence", err.Message)
				}
				return
			}
			if err.Message != closed {
				t.Fatalf("the window read %q, want the server's own sentence", err.Message)
			}
			if detail := string(e2JSON(err.Detail)); !strings.Contains(detail, `"reason":"`+api.ReasonSourceUnavailable+`"`) {
				t.Fatalf("the refusal's detail = %s, want the server's reason", detail)
			}
			// The same refusal on any other hosted door is passed through too.
			if _, err := w.call("agents.hosted_list", map[string]string{"org": hostedTestOrg}); err == nil || err.Code != appwire.CodeForbidden || err.Message != closed {
				t.Fatalf("the chat list answered %v, want the server's sentence", err)
			}
		})
	}
}

func TestAppHostedV8ListAvailabilityAndHostingPolicy(t *testing.T) {
	const refusal = "This chat list is unavailable to you."
	const policyWords = "  Your organization runs its chats on its own server.  "
	for _, tc := range []struct {
		name      string
		status    int
		refusal   string
		list      string
		available bool
		hosting   map[string]string
		errorCode string
	}{
		{name: "enabled with policy", available: true,
			list:    `{"sessions":[],"hosting":{"local_sessions":"refuse","words":"` + policyWords + `"}}`,
			hosting: map[string]string{"local_sessions": "refuse", "words": policyWords}},
		{name: "enabled with empty policy values", available: true,
			list:    `{"sessions":[],"hosting":{"local_sessions":"","words":""}}`,
			hosting: map[string]string{"local_sessions": "", "words": ""}},
		{name: "enabled without policy", available: true, list: `{"sessions":[]}`},
		{name: "disabled", status: http.StatusNotFound},
		// What a real organization server with hosted chats off answers: its mux's own sentence for a route it lacks.
		{name: "disabled on an organization server", status: http.StatusNotFound, refusal: api.EndpointNotFound},
		{name: "written 404 refusal", status: http.StatusNotFound, refusal: refusal, errorCode: appwire.CodeConflict},
		{name: "unauthorized", status: http.StatusUnauthorized, errorCode: appwire.CodeSignedOut},
		{name: "forbidden", status: http.StatusForbidden, errorCode: appwire.CodeSignedOut},
		{name: "unreachable", errorCode: appwire.CodeUnreachable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostedTestHome(t)
			f := newHostedTestServer(t)
			f.status, f.refusal, f.list = tc.status, tc.refusal, tc.list
			if tc.errorCode == appwire.CodeUnreachable {
				f.server.Close()
			}
			w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
			raw, err := w.call("agents.hosted_list", map[string]string{"org": hostedTestOrg})
			if tc.errorCode != "" {
				if err == nil || err.Code != tc.errorCode || (tc.refusal != "" && err.Message != tc.refusal) {
					t.Fatalf("error = %v, want %s and any server refusal unchanged", err, tc.errorCode)
				}
				return
			}
			if err != nil {
				t.Fatalf("list failed: %v", err)
			}
			var got struct {
				Agents    []appwire.Agent `json:"agents"`
				Available *bool           `json:"available"`
				Hosting   json.RawMessage `json:"hosting"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if got.Agents == nil || len(got.Agents) != 0 || got.Available == nil || *got.Available != tc.available {
				t.Fatalf("list = %s, want empty agents and available = %t", raw, tc.available)
			}
			if tc.hosting == nil {
				if got.Hosting != nil {
					t.Fatalf("hosting = %s, want absent", got.Hosting)
				}
				return
			}
			var hosting map[string]string
			if err := json.Unmarshal(got.Hosting, &hosting); err != nil || !reflect.DeepEqual(hosting, tc.hosting) {
				t.Fatalf("hosting = %s, want %v (decode: %v)", got.Hosting, tc.hosting, err)
			}
		})
	}
}

func TestAppHostedMessageFilesFromLocalStagingAndFirstDraft(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.messageFiles = true
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	path := filepath.Join(t.TempDir(), "screenshot.png")
	const image = "image bytes from the desktop"
	if err := os.WriteFile(path, []byte(image), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(clientID, words string) {
		t.Helper()
		frame := hostedTestNext(t, f.calls)
		var args remote.SubmitArgs
		if frame.Method != remote.MethodFollowUp || json.Unmarshal(frame.Payload, &args) != nil ||
			args.ClientID != clientID || args.Text != words || len(args.Files) != 1 ||
			args.Files[0].Name != "screenshot.png" || string(args.Files[0].Bytes) != image {
			t.Fatalf("hosted send = %s %+v", frame.Method, args)
		}
	}
	id := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]any{
		"org": hostedTestOrg, "text": "first", "client_id": "first-draft",
		"attachments": []map[string]string{{"kind": "file", "path": path}},
	}).Agent.ID
	_ = hostedTestNext(t, f.calls) // hello
	check("first-draft", "first")
	staged := hostedTestCall[appwire.AttachmentResult](t, w, "attachments.add",
		map[string]string{"agent": id, "kind": "file", "path": path}).Attachment
	send := map[string]any{"id": id, "text": "", "client_id": "next-draft", "attachments": []string{staged.ID}}
	hostedTestCall[appwire.TurnResult](t, w, "agents.send", send)
	check("next-draft", "")
	if _, err := w.call("agents.send", send); err == nil || err.Code != appwire.CodeNotFound {
		t.Fatalf("sent attachment was still staged: %v", err)
	}
	hostedTestCall[appwire.Empty](t, w, "attachments.remove", map[string]string{"agent": id, "id": staged.ID})
}

// A MESSAGE WAITING ON A HOSTED CHAT IS RECONCILED WHEN THE WINDOW COMES BACK.
// It leaves the waiting list when its turn's frame arrives. A window that was
// away then (a laptop asleep) never saw the frame and showed the message as
// waiting for ever, and the person could not clear it. On every attach the
// list is checked against the chat's computer: a message the transcript shows
// has run and leaves quietly, one that neither ran nor still waits leaves and
// is reported with its words, and one that still waits stays.
func TestAppHostedWaitingMessagesAreReconciledOnReattach(t *testing.T) {
	queueOf := func(data any) []string {
		ids := []string{}
		for _, q := range data.(appwire.QueueChanged).Queued {
			ids = append(ids, q.ID)
		}
		return ids
	}
	start := func(t *testing.T) (*hostedTestServer, *actionWire, *appRecorder, string) {
		t.Helper()
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		w, out := hostedTestBackend(t, f.server.URL, f.bearer)
		id := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]any{
			"org": hostedTestOrg, "text": "first", "client_id": "ran-while-away",
		}).Agent.ID
		for _, clientID := range []string{"stopped-while-away", "still-waiting"} {
			hostedTestCall[appwire.TurnResult](t, w, "agents.send", map[string]any{"id": id, "text": "words of " + clientID, "client_id": clientID})
		}
		out.waitFor(t, 5*time.Second, func(event string, data any) bool {
			return event == appwire.EventQueueChanged && len(queueOf(data)) == 3
		})
		// The window loses the chat with all three still shown as waiting.
		f.dropWire()
		hostedTestNext(t, f.closed)
		out.waitFor(t, 5*time.Second, func(event string, data any) bool {
			changed, ok := data.(appwire.AgentChanged)
			return ok && event == appwire.EventAgentChanged && changed.Agent.ID == id && changed.Agent.State == appwire.StateStopped
		})
		f.mu.Lock()
		f.history = []session.DisplayEntry{
			{Role: "user", Text: "first", Person: &session.PersonMark{ClientID: "ran-while-away"}},
			{Role: "assistant", Text: "Its reply."},
		}
		f.mu.Unlock()
		return f, w, out, id
	}
	last := func(t *testing.T, out *appRecorder) []string {
		t.Helper()
		out.mu.Lock()
		defer out.mu.Unlock()
		for i := len(out.events) - 1; i >= 0; i-- {
			if out.events[i] == appwire.EventQueueChanged {
				return queueOf(out.data[i])
			}
		}
		return nil
	}

	t.Run("the chat's computer says what still waits", func(t *testing.T) {
		f, w, out, id := start(t)
		f.mu.Lock()
		f.queued = &[]string{"still-waiting"}
		f.mu.Unlock()
		hostedTestCall[appwire.Agent](t, w, "agents.open", map[string]string{"id": id})
		if got := last(t, out); !reflect.DeepEqual(got, []string{"still-waiting"}) {
			t.Fatalf("after coming back the window shows %v as waiting, want only the message that still waits", got)
		}
		at := out.waitFor(t, 5*time.Second, func(event string, data any) bool {
			added, ok := data.(appwire.EntryAdded)
			return ok && added.Entry.ID == "queue-error:stopped-while-away"
		})
		out.mu.Lock()
		entry := out.data[at].(appwire.EntryAdded).Entry
		reported := 0
		for _, data := range out.data {
			if added, ok := data.(appwire.EntryAdded); ok && strings.HasPrefix(added.Entry.ID, "queue-error:") {
				reported++
			}
		}
		out.mu.Unlock()
		if entry.Kind != appwire.EntryError || entry.Agent != id || entry.Text != hostedQueuedDidNotRun+"\n\nwords of stopped-while-away" || reported != 1 {
			t.Fatalf("the stopped message's report = %+v, and %d reports in all", entry, reported)
		}
	})

	t.Run("an older session host says nothing about what waits", func(t *testing.T) {
		_, w, out, id := start(t)
		hostedTestCall[appwire.Agent](t, w, "agents.open", map[string]string{"id": id})
		if got := last(t, out); !reflect.DeepEqual(got, []string{"stopped-while-away", "still-waiting"}) {
			t.Fatalf("with no word on what waits the window shows %v, want only the message the transcript shows removed", got)
		}
		out.mu.Lock()
		defer out.mu.Unlock()
		for _, data := range out.data {
			if added, ok := data.(appwire.EntryAdded); ok && strings.HasPrefix(added.Entry.ID, "queue-error:") {
				t.Fatalf("a message was reported as not run on no evidence: %+v", added.Entry)
			}
		}
	})
}

// hostedTestSends is how many messages the chat's computer was given, and
// the requests to make a chat, as the server saw them.
func hostedTestMade(f *hostedTestServer) int {
	made := 0
	for _, request := range f.requests() {
		if strings.HasPrefix(request, "POST /v1/hosted/sessions") {
			made++
		}
	}
	return made
}

// hostedTestSent drains the frames the server saw and counts the messages.
func hostedTestSent(f *hostedTestServer) int {
	sent := 0
	for {
		select {
		case frame := <-f.calls:
			if frame.Method == remote.MethodSubmit || frame.Method == remote.MethodFollowUp {
				sent++
			}
		case <-time.After(200 * time.Millisecond):
			return sent
		}
	}
}

// hostedTestMadeChat is the chat a refused create names in its detail.
func hostedTestMadeChat(t *testing.T, err *appwire.Error) string {
	t.Helper()
	return hostedTestMadeDetail(t, err).Agent
}

// hostedTestMadeDetail is a refused create's whole chat_made detail.
func hostedTestMadeDetail(t *testing.T, err *appwire.Error) appwire.HostedChatMade {
	t.Helper()
	if err == nil {
		t.Fatal("the create was not refused")
	}
	raw, _ := json.Marshal(err.Detail)
	var made appwire.HostedChatMade
	if json.Unmarshal(raw, &made) != nil || made.Reason != appwire.ReasonHostedChatMade || made.Agent == "" {
		t.Fatalf("the refusal does not name the chat it made: %+v", err)
	}
	return made
}

// hostedTestAccepted is how many messages the chat's computer took.
func hostedTestAccepted(f *hostedTestServer) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accepted
}

// hostedTestWired is whether any request opened the chat's wire.
func hostedTestWired(f *hostedTestServer) bool {
	return slices.ContainsFunc(f.requests(), func(r string) bool { return strings.Contains(r, "/wire") })
}

// A CHAT STARTED IN A PROJECT IS MADE ONLY WHERE THE SERVER FILES IT AS IT
// MAKES IT. An older server makes the chat, drops ?workstream= and runs the
// first message outside the project; it lists no org_coding_chat_project, so
// nothing is made there and nothing runs.
func TestAppHostedProjectChatNeedsTheServersFilingOnCreate(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	ask := map[string]string{"org": hostedTestOrg, "text": "Start in the project.", "workstream": "ws_checkout", "client_id": "draft-project"}
	for _, server := range []struct {
		name     string
		features []string
	}{{"older than the route", nil}, {"hosting without filing", []string{api.FeatureOrgChatPayer}}} {
		f.mu.Lock()
		f.features, f.seen = server.features, nil
		f.mu.Unlock()
		_, err := w.call("agents.create", ask)
		if err == nil || err.Code != appwire.CodeUnknownMethod || !strings.Contains(err.Message, "can't start a chat in a project") {
			t.Fatalf("%s: create in a project = %v, want a plain unavailable refusal", server.name, err)
		}
		if err.Detail != nil {
			t.Fatalf("%s: a refusal before anything was made names a chat: %+v", server.name, err.Detail)
		}
		if want := []string{"GET /v1/features"}; !slices.Equal(f.requests(), want) {
			t.Fatalf("%s: requests = %v, want %v (no chat made)", server.name, f.requests(), want)
		}
		if sent := hostedTestSent(f); sent != 0 {
			t.Fatalf("%s: %d first turns ran", server.name, sent)
		}
	}
	f.mu.Lock()
	f.features, f.seen = []string{api.FeatureOrgCodingChatProject}, nil
	f.mu.Unlock()
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask).Agent
	if got.ID != f.session+"_"+hostedTestOrg {
		t.Fatalf("create in a project = %+v", got.Agent)
	}
	// Who is signed in is read before the start's record (apphosted_record.go).
	want := []string{"GET /v1/features", "GET /v1/me", "POST /v1/hosted/sessions?workstream=ws_checkout", "GET /v1/hosted/sessions/" + f.session + "/wire"}
	if !slices.Equal(f.requests(), want) {
		t.Fatalf("requests = %v, want %v", f.requests(), want)
	}
	if sent := hostedTestSent(f); sent != 1 {
		t.Fatalf("%d first turns ran, want 1", sent)
	}
}

// A FIRST MESSAGE THE CHAT'S COMPUTER REFUSES LEAVES THE CHAT NAMED. A session
// host older than message files is known only once the chat is made, so the
// refusal names that chat; the window sends again to it without the file, and
// the server ends with one chat and one first turn.
func TestAppHostedRefusedFirstMessageIsSentAgainToTheSameChat(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	// A chat just made holds nothing yet.
	f.history = []session.DisplayEntry{}
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := w.call("agents.create", map[string]any{
		"org": hostedTestOrg, "text": "Read the notes.", "client_id": "draft-files",
		"attachments": []map[string]string{{"kind": "file", "path": path}},
	})
	if err == nil || err.Code != appwire.CodeUnknownMethod {
		t.Fatalf("create with a file on an older session host = %v", err)
	}
	if made := hostedTestMadeDetail(t, err); made.Unconfirmed || made.Misplaced {
		t.Fatalf("a refusal before anything was sent reads as %+v, want a plain made chat", made)
	}
	id := hostedTestMadeChat(t, err)
	if id != f.session+"_"+hostedTestOrg {
		t.Fatalf("the refusal named %s, the server made %s", id, f.session)
	}
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", map[string]any{
		"org": hostedTestOrg, "text": "Read the notes.", "client_id": "draft-files", "chat": id,
	}).Agent
	if got.ID != id {
		t.Fatalf("sent again = %+v, want chat %s", got.Agent, id)
	}
	if made, sent := hostedTestMade(f), hostedTestSent(f); made != 1 || sent != 1 {
		t.Fatalf("chats made = %d, first turns = %d; want one of each", made, sent)
	}
	if _, err := w.call("agents.create", map[string]any{"org": hostedTestOrg, "text": "x", "chat": id}); err == nil || err.Code != appwire.CodeBadParams {
		t.Fatalf("sent again without its client id = %v", err)
	}
	if _, err := w.call("agents.create", map[string]any{"org": hostedTestOrg, "text": "x", "client_id": "c", "chat": orgID('b') + "_factory_1111111111111111"}); err == nil || err.Code != appwire.CodeBadParams {
		t.Fatalf("sent to another organization's chat = %v", err)
	}
}

// A FIRST MESSAGE WHOSE ACKNOWLEDGEMENT IS LOST IS NOT RUN TWICE. The chat's
// computer took it and the wire closed before it answered: the create names
// the chat, and sending again finds the message in its transcript and sends
// nothing.
func TestAppHostedLostFirstAcknowledgementRunsOnce(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.messageFiles = true
	f.dropOnSend = true
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-lost"}
	_, err := w.call("agents.create", ask)
	if err == nil {
		t.Fatal("a create whose first message was never answered succeeded")
	}
	if made := hostedTestMadeDetail(t, err); made.Unconfirmed {
		t.Fatalf("a lost acknowledgement on a host that keeps message ids reads as unconfirmed: %+v", made)
	}
	id := hostedTestMadeChat(t, err)
	f.mu.Lock()
	f.dropOnSend = false
	f.mu.Unlock()
	ask["chat"] = id
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask).Agent
	if got.ID != id {
		t.Fatalf("sent again = %+v, want chat %s", got.Agent, id)
	}
	if made, sent := hostedTestMade(f), hostedTestSent(f); made != 1 || sent != 1 {
		t.Fatalf("chats made = %d, first turns = %d; want one of each", made, sent)
	}
}

// A CHAT THE SERVER DID NOT FILE WHERE IT WAS ASKED IS GIVEN NOTHING. A server
// that lists org_coding_chat_project and answers the create with no project,
// or with another one, has made a chat whose first message would run outside
// the project the person picked. The create names the chat as misplaced and
// neither attaches nor sends; sending again to it, bound to the project the
// person asked for, finds it still misplaced and sends nothing either.
func TestAppHostedMisplacedCreateStartsNoTurnOnFirstTryOrRetry(t *testing.T) {
	for _, answered := range []struct{ name, project string }{{"no project", ""}, {"another project", "ws_other"}} {
		t.Run(answered.name, func(t *testing.T) {
			hostedTestHome(t)
			f := newHostedTestServer(t)
			f.messageFiles = true
			f.features = []string{api.FeatureOrgCodingChatProject}
			f.createWorkstream = hostedTestProject(answered.project)
			w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
			ask := map[string]any{"org": hostedTestOrg, "text": "Fix checkout.", "workstream": "ws_checkout", "client_id": "draft-misplaced"}
			_, err := w.call("agents.create", ask)
			made := hostedTestMadeDetail(t, err)
			if !made.Misplaced || made.Workstream != answered.project || err.Code != appwire.CodeConflict {
				t.Fatalf("create answered in %q = %v %+v, want a misplaced chat in %q", answered.project, err, made, answered.project)
			}
			if hostedTestWired(f) {
				t.Fatalf("a misplaced chat was attached: %v", f.requests())
			}
			// Sending again to it, bound to the project asked for.
			ask["chat"] = made.Agent
			_, err = w.call("agents.create", ask)
			if again := hostedTestMadeDetail(t, err); !again.Misplaced || again.Workstream != answered.project {
				t.Fatalf("retry to a misplaced chat = %v %+v", err, again)
			}
			if hostedTestWired(f) {
				t.Fatalf("a retry attached a misplaced chat: %v", f.requests())
			}
			if made, sent := hostedTestMade(f), hostedTestSent(f); made != 1 || sent != 0 {
				t.Fatalf("chats made = %d, first turns = %d; want one chat and no turn", made, sent)
			}
		})
	}
}

// A RETRY IS BOUND TO THE PROJECT THE FIRST TRY ASKED FOR, and checked against
// where the server files the chat now. A chat filed correctly whose first
// message was refused is sent it once; a chat moved between the failed send
// and the retry is sent nothing; a retry that names another placement than
// the chat's is sent nothing; and once the chat is back where it was asked to
// be, the retry sends the message, once.
func TestAppHostedRetryChecksTheChatIsStillInItsProject(t *testing.T) {
	hostedTestHome(t)
	f := newHostedTestServer(t)
	f.messageFiles = true
	f.features = []string{api.FeatureOrgCodingChatProject}
	f.refuseSend = "The session is still starting."
	w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
	ask := map[string]any{"org": hostedTestOrg, "text": "Fix checkout.", "workstream": "ws_checkout", "client_id": "draft-moved", "model": "model-a"}
	_, err := w.call("agents.create", ask)
	made := hostedTestMadeDetail(t, err)
	if made.Misplaced || made.Unconfirmed {
		t.Fatalf("a refused first message in the right project reads as %+v", made)
	}
	if hostedTestAccepted(f) != 0 {
		t.Fatal("the refused first message ran")
	}
	ask["chat"] = made.Agent
	// Moved to another project between the failed send and the retry.
	f.mu.Lock()
	f.madeIn = hostedTestProject("ws_other")
	f.mu.Unlock()
	if _, err := w.call("agents.create", ask); !hostedTestMadeDetail(t, err).Misplaced {
		t.Fatalf("retry to a moved chat = %v", err)
	}
	// A retry that asks for another placement than the first try's.
	f.mu.Lock()
	f.madeIn = hostedTestProject("ws_checkout")
	f.mu.Unlock()
	for _, other := range []string{"", "ws_other"} {
		changed := maps.Clone(ask)
		changed["workstream"] = other
		if _, err := w.call("agents.create", changed); !hostedTestMadeDetail(t, err).Misplaced {
			t.Fatalf("retry asking for %q to a chat in ws_checkout = %v", other, err)
		}
	}
	if hostedTestAccepted(f) != 0 {
		t.Fatal("a misplaced retry ran the first message")
	}
	// Back where it was asked to be: the retry sends it, once.
	got := hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask).Agent
	if got.ID != made.Agent {
		t.Fatalf("retry = %+v, want chat %s", got.Agent, made.Agent)
	}
	if made, accepted := hostedTestMade(f), hostedTestAccepted(f); made != 1 || accepted != 1 {
		t.Fatalf("chats made = %d, first turns = %d; want one of each", made, accepted)
	}
	if slices.ContainsFunc(f.requests(), func(r string) bool {
		return strings.Contains(r, "model=") && !strings.HasPrefix(r, "POST /v1/hosted/sessions?")
	}) {
		t.Fatalf("a retry changed the chat's model: %v", f.requests())
	}
}

// ON A HOST THAT KEEPS MESSAGE IDS, A REFUSED FIRST MESSAGE AND A TAKEN ONE
// WHOSE ANSWER WAS LOST ARE TOLD APART. The refusal is a plain made chat and
// the retry sends the message; the lost answer is a plain made chat too, and
// the retry finds the message by its id and sends nothing. Either way one turn
// runs.
func TestAppHostedRefusedAndLostFirstMessagesOnACurrentHost(t *testing.T) {
	for _, lost := range []bool{false, true} {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.messageFiles = true
		if lost {
			f.dropOnSend = true
		} else {
			f.refuseSend = "The session is still starting."
		}
		w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-current"}
		_, err := w.call("agents.create", ask)
		made := hostedTestMadeDetail(t, err)
		if made.Unconfirmed || made.Misplaced {
			t.Fatalf("lost=%v: the failure reads as %+v; a host that keeps ids needs no look first", lost, made)
		}
		f.mu.Lock()
		f.dropOnSend = false
		f.mu.Unlock()
		ask["chat"] = made.Agent
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		frames := 2
		if lost {
			frames = 1
		}
		if made, sent, accepted := hostedTestMade(f), hostedTestSent(f), hostedTestAccepted(f); made != 1 || sent != frames || accepted != 1 {
			t.Fatalf("lost=%v: chats made = %d, sends = %d, turns = %d; want 1, %d, 1", lost, made, sent, accepted, frames)
		}
	}
}

// ON A SESSION HOST THAT KEEPS NO MESSAGE IDS, AN UNCERTAIN FIRST MESSAGE IS
// NEVER SENT AGAIN ON ITS OWN. The create says the outcome is unconfirmed. A
// retry opens the chat and reads it: words it already shows are not sent
// again; a chat that does not show them yet is answered unconfirmed with
// nothing sent; only a deliberate resend sends them.
func TestAppHostedOlderHostNeverSendsAnUncertainFirstMessageTwice(t *testing.T) {
	for _, shown := range []bool{true, false} {
		hostedTestHome(t)
		f := newHostedTestServer(t)
		f.history = []session.DisplayEntry{}
		f.dropOnSend = true
		f.dropUnrecorded = !shown
		w, _ := hostedTestBackend(t, f.server.URL, f.bearer)
		ask := map[string]any{"org": hostedTestOrg, "text": "Run the migration.", "client_id": "draft-older"}
		_, err := w.call("agents.create", ask)
		made := hostedTestMadeDetail(t, err)
		if !made.Unconfirmed {
			t.Fatalf("shown=%v: a lost answer on a host without message ids reads as %+v, want unconfirmed", shown, made)
		}
		f.mu.Lock()
		f.dropOnSend = false
		f.mu.Unlock()
		ask["chat"] = made.Agent
		if shown {
			hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		} else if _, err := w.call("agents.create", ask); !hostedTestMadeDetail(t, err).Unconfirmed || err.Code != appwire.CodeUncertain {
			t.Fatalf("a retry the chat can't confirm = %v, want unconfirmed", err)
		}
		if made, sent := hostedTestMade(f), hostedTestSent(f); made != 1 || sent != 1 {
			t.Fatalf("shown=%v: chats made = %d, sends = %d; want one of each, with no automatic second send", shown, made, sent)
		}
		if shown {
			continue
		}
		// The person opened the chat, saw nothing, and chose to send it again.
		ask["resend"] = true
		hostedTestCall[struct{ Agent hostedTestRow }](t, w, "agents.create", ask)
		if sent := hostedTestSent(f); sent != 1 {
			t.Fatalf("a deliberate resend sent %d messages, want 1", sent)
		}
	}
}

package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/session"
)

type orgQueueAgent struct {
	*fakeAgent
	admitted chan orgQueueMessage
	refuse   error
}

type orgQueueMessage struct {
	message session.Submission
	events  chan session.Event
}

func (a *orgQueueAgent) FollowUpMessage(message session.Submission) (<-chan session.Event, error) {
	if a.refuse != nil {
		return nil, a.refuse
	}
	events := make(chan session.Event, 1)
	a.admitted <- orgQueueMessage{message: message, events: events}
	return events, nil
}

func (a *orgQueueAgent) SubmitMessage(_ context.Context, message session.Submission) (<-chan session.Event, error) {
	return a.FollowUpMessage(message)
}

func TestOrgInitialMessageKeepsAuthenticatedAuthor(t *testing.T) {
	a := &orgQueueAgent{fakeAgent: &fakeAgent{}, admitted: make(chan orgQueueMessage, 1)}
	e := engineOn(a.fakeAgent)
	e.Agent, e.OrgSession = a, true
	ann := dialSession(t, NewSession(e, true))
	ann.hello(Hello{Version: Version, Surface: "ann", OrgAuthor: "Ann Avery"})
	ann.ok(10, MethodSubmit, SubmitArgs{Text: "First message", From: "Spoof"})
	admitted := <-a.admitted
	defer close(admitted.events)
	if admitted.message.From != "Ann Avery" {
		t.Fatalf("initial message author = %q", admitted.message.From)
	}
}

func TestOrgActivityQueueSendsWithoutTakingKeyboard(t *testing.T) {
	a := &orgQueueAgent{fakeAgent: &fakeAgent{}, admitted: make(chan orgQueueMessage, 3)}
	e := engineOn(a.fakeAgent)
	e.Agent, e.OrgSession = a, true
	sess := NewSession(e, true)
	bob, ann := dialSession(t, sess), dialSession(t, sess)
	bob.hello(Hello{Version: Version, Surface: "bob", OrgAuthor: "Bob Lee"})
	welcome := decode[Welcome](t, ann.hello(Hello{Version: Version, Surface: "ann", OrgAuthor: "Ann Avery", Back: true}).Payload)
	if welcome.Driver.Yours || !welcome.OrgMessages {
		t.Fatalf("Ann: driver %+v, org messages %v", welcome.Driver, welcome.OrgMessages)
	}
	first := decode[StreamRef](t, bob.ok(10, MethodFollowUp, SubmitArgs{Text: "first", From: "Spoof"}).Payload)
	second := decode[StreamRef](t, ann.ok(10, MethodFollowUp, SubmitArgs{Text: "second", From: "Spoof"}).Payload)
	one, two := <-a.admitted, <-a.admitted
	defer close(two.events)
	if one.message.From != "Bob Lee" || two.message.From != "Ann Avery" {
		t.Fatalf("author: %q then %q", one.message.From, two.message.From)
	}
	// Even if the next provider event is already buffered, the room sees the first turn first.
	two.events <- session.Event{Kind: session.EventNotice, Text: "second response"}
	one.events <- session.Event{Kind: session.EventNotice, Text: "first response"}
	close(one.events)
	for _, link := range []*link{ann, bob} {
		for _, wanted := range []struct {
			stream uint64
			author string
		}{{first.Stream, "Bob Lee"}, {second.Stream, "Ann Avery"}} {
			frame := link.await(func(f Frame) bool { return f.Kind == "turn" })
			turn := decode[Turn](t, frame.Payload)
			if turn.Stream != wanted.stream || turn.From != wanted.author {
				t.Fatalf("turn = %+v, want %+v", turn, wanted)
			}
		}
	}
}

func TestOrgMessageFilesTravelWithTheQueuedTurn(t *testing.T) {
	a := &orgQueueAgent{fakeAgent: &fakeAgent{}, admitted: make(chan orgQueueMessage, 1)}
	e := engineOn(a.fakeAgent)
	e.Agent, e.OrgSession, e.Workspace = a, true, t.TempDir()
	sess := NewSession(e, true)
	bob, ann := dialSession(t, sess), dialSession(t, sess)
	bob.hello(Hello{Version: Version, Surface: "bob", OrgAuthor: "Bob Lee"})
	welcome := decode[Welcome](t, ann.hello(Hello{Version: Version, Surface: "ann", OrgAuthor: "Ann Avery", Back: true}).Payload)
	if welcome.Driver.Yours || !welcome.OrgMessageFiles {
		t.Fatalf("Ann: driver %+v, org message files %v", welcome.Driver, welcome.OrgMessageFiles)
	}
	const words = "Check this screenshot."
	args := SubmitArgs{Text: words, ClientID: "with-files", Files: []WireFile{
		{Name: "screenshot.png", Bytes: []byte("first picture")},
		{Name: "screenshot.png", Bytes: []byte("second picture")},
	}}
	ann.ok(10, MethodFollowUp, args)
	got := <-a.admitted
	defer close(got.events)
	message := got.message
	if message.Said == nil || *message.Said != words || message.From != "Ann Avery" || len(message.Attachments) != 2 {
		t.Fatalf("queued message = %+v", message)
	}
	if message.Attachments[0].Path == message.Attachments[1].Path {
		t.Fatal("two files of the same name went to the same path")
	}
	for i, file := range message.Attachments {
		path := filepath.Join(e.Workspace, file.Path)
		data, err := os.ReadFile(path)
		if err != nil || string(data) != string(args.Files[i].Bytes) || !strings.Contains(message.Text, path) {
			t.Fatalf("file %q = %q, %v, agent text %q", file.Path, data, err, message.Text)
		}
	}
	got.events <- session.Event{Kind: session.EventNotice, Text: "response"}
	for _, link := range []*link{bob, ann} {
		frame := link.await(func(frame Frame) bool { return frame.Kind == "turn" })
		turn := decode[Turn](t, frame.Payload)
		if turn.Said != words || turn.ClientID != args.ClientID || len(turn.Attachments) != 2 || turn.Attachments[0].Path != message.Attachments[0].Path {
			t.Fatalf("shared turn = %+v", turn)
		}
	}
}

func TestOrgMessageFilesLeaveNothingWhenAdmissionFails(t *testing.T) {
	a := &orgQueueAgent{fakeAgent: &fakeAgent{}, refuse: errors.New("work is paused")}
	e := engineOn(a.fakeAgent)
	e.Agent, e.OrgSession, e.Workspace = a, true, t.TempDir()
	sender := dialSession(t, NewSession(e, true))
	sender.hello(Hello{Version: Version, Surface: "bob", OrgAuthor: "Bob Lee"})
	for _, name := range []string{"../elsewhere.png", "screenshot.png"} {
		if frame := sender.call(10, MethodFollowUp, SubmitArgs{Files: []WireFile{{Name: name, Bytes: []byte("picture")}}}); frame.Error == "" {
			t.Fatalf("accepted %s", name)
		}
	}
	entries, err := os.ReadDir(filepath.Join(e.Workspace, "Attachments"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("leftover files = %v, %v", entries, err)
	}
}

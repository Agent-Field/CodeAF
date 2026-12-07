package appwire

import (
	"encoding/json"
	"testing"
)

func TestChatsStartRequiresDestinationAndFirstMessage(t *testing.T) {
	for _, tc := range []struct {
		params string
		want   string
	}{
		{`{"text":"hello","model":"provider/model"}`, CodeBadParams},
		{`{"destination":"dev_remote","model":"provider/model"}`, CodeBadParams},
		{`{"destination":"dev_remote","text":"hello","model":"provider/model","workspace":"/tmp"}`, CodeBadParams},
	} {
		_, err := Call(&fakeEngine{}, "chats.start", json.RawMessage(tc.params))
		if got := codeOf(err); got != tc.want {
			t.Errorf("%s: got %v (%v), want %v", tc.params, got, err, tc.want)
		}
	}
}

type startTestEngine struct {
	*fakeEngine
	request ChatStartParams
}

func (*startTestEngine) ChatsStartOffered() bool { return true }

func (e *startTestEngine) StartChat(p ChatStartParams) (ChatStartResult, error) {
	e.request = p
	return ChatStartResult{Cell: "remote-cell"}, nil
}

func TestChatsCreateRoutesToDestinationThroughChatsStart(t *testing.T) {
	e := &startTestEngine{fakeEngine: &fakeEngine{}}
	out, err := Call(e, "chats.create", json.RawMessage(`{"destination":"dev_remote","model":"provider/model","text":"hello","approval":"quoted"}`))
	if err != nil || e.request.Destination != "dev_remote" || e.request.Approval != "quoted" {
		t.Fatalf("create = %v, %v. forwarded request = %+v", out, err, e.request)
	}
	if e.fakeEngine.created.Text != "" {
		t.Fatal("remote create also created a local chat")
	}
}

func TestChatsStartCarriesFolderAndAttachments(t *testing.T) {
	e := &startTestEngine{fakeEngine: &fakeEngine{}}
	p := json.RawMessage(`{"destination":"dev_remote","model":"provider/model","text":"Use this","folder":"projects/demo","attachments":[{"kind":"file","path":"/picked/note.txt"},{"kind":"paste","text":"pasted context"}]}`)
	if _, err := Call(e, "chats.start", p); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(e.request)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Folder      string
		Attachments []AttachSource
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Folder != "projects/demo" || len(got.Attachments) != 2 {
		t.Fatalf("remote start params = %s, %v", raw, err)
	}
}

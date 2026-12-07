package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// An Ask can name the files it is about and show a picture beside each
// answer. Only live files of the task's own workstream are accepted, and a
// picture must be an uploaded image, so the decider never gets a link to
// something that is not there.
func TestAnAskNamesItsFilesAndAnswerPicturesFromItsWorkstream(t *testing.T) {
	o, path := taskOrg(t, "edit")
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	var draft, picture factory.WorkstreamFile
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "document", Name: "Launch copy", BodyMD: "Two versions."}, 201, &draft)
	o.do(t, "santosh", "POST", path+"/files", -1, api.FileNew{Kind: "upload", Name: "hero-a.png", Mime: "image/png", Data: []byte{0x89, 'P', 'N', 'G', 0, 0, 'a'}}, 201, &picture)

	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Pick the hero", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	d := &agentDoor{h: o.h, id: ws, asker: "santosh"}
	ask := func(files, pic string) error {
		_, err := d.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+task.ID+`","ask":{"title":"Which hero?","files":[`+files+`],"options":[{"label":"Hero A","recommended":true,"picture":"`+pic+`"},{"label":"Hero B"}]}}`))
		return err
	}
	if err := ask(`"no-such-file"`, ""); err == nil {
		t.Fatal("an Ask named a file the workstream does not have")
	}
	if err := ask(`"`+draft.ID+`"`, draft.ID); err == nil {
		t.Fatal("a document was accepted as an answer's picture")
	}
	if err := ask(`"`+draft.ID+`"`, picture.ID); err != nil {
		t.Fatal(err)
	}
	got := o.one(t, path, task.ID)
	if got.Ask == nil || len(got.Ask.Files) != 1 || got.Ask.Files[0] != draft.ID ||
		got.Ask.Options[0].Picture != picture.ID || got.Ask.Options[1].Picture != "" {
		t.Fatalf("Ask = %+v", got.Ask)
	}
}

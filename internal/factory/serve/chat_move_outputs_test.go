package serve

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestChatMoveOutputsAndUndoKeepTheExactOwnedRows(t *testing.T) {
	o := newWSOrg(t)
	from := o.create(t, "santosh", api.WorkstreamNew{Name: "Source"}).ID
	to := o.create(t, "santosh", api.WorkstreamNew{Name: "Destination"}).ID
	chat := contractChat(t, o, from, "")
	source := "/v1/workstreams/" + from
	taskPath := source + "/tasks"
	doer := factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}
	came := factory.TaskCameFrom{Kind: factory.TaskByChat, ChatID: chat.ID}
	task := o.task(t, "santosh", source, api.TaskCreate{Title: "From chat", DoneBy: doer, CameFrom: &came})
	stays := o.task(t, "santosh", source, api.TaskCreate{Title: "Independent", DoneBy: doer})
	const fileID = "file_from_chat"
	_, err := o.h.config.Store.EditWorkstreamFiles(from, time.Now().UTC().Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		files[fileID] = factory.WorkstreamFile{
			FromChat: chat.ID, Name: "Release checklist", Kind: factory.FileLink, URL: "https://example.test/checklist",
			MadeBy: factory.FileMaker{Kind: factory.MakerPerson, ID: "santosh"},
		}
		return []string{fileID}, true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/resources/chat/" + chat.ID + "/move"
	var preview struct {
		TaskCount int    `json:"task_count"`
		FileCount int    `json:"file_count"`
		Allowed   bool   `json:"can_move_outputs"`
		Rev       string `json:"rev"`
	}
	o.do(t, "santosh", "GET", path+"/preview?to="+to, -1, nil, http.StatusOK, &preview)
	if preview.TaskCount != 1 || preview.FileCount != 1 || !preview.Allowed || preview.Rev == "" {
		t.Fatalf("preview = %+v", preview)
	}
	req := map[string]string{"to": to, "include": "chat_tasks_files", "expected_from": from, "rev": "stale"}
	o.do(t, "santosh", "POST", path, -1, req, http.StatusPreconditionFailed, nil)
	req["rev"] = preview.Rev
	o.do(t, "abir", "POST", path, -1, req, http.StatusNotFound, nil)
	chatFolder := o.h.chatDir(from, "santosh", chat.ID)
	meta, found := readChatMeta(chatFolder)
	if !found {
		t.Fatal("chat metadata missing")
	}
	meta.DefaultSkills = []string{"release"}
	if err := writeChatMeta(chatFolder, meta); err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "POST", path, -1, req, http.StatusPreconditionFailed, nil)
	o.do(t, "santosh", "GET", path+"/preview?to="+to, -1, nil, http.StatusOK, &preview)
	req["rev"] = preview.Rev
	var moved struct {
		MovedTasks int    `json:"moved_tasks"`
		MovedFiles int    `json:"moved_files"`
		Token      string `json:"undo_token"`
	}
	o.do(t, "santosh", "POST", path, -1, req, http.StatusOK, &moved)
	if moved.MovedTasks != 1 || moved.MovedFiles != 1 || moved.Token == "" {
		t.Fatalf("receipt = %+v", moved)
	}
	target := "/v1/workstreams/" + to + "/tasks/"
	o.do(t, "santosh", "GET", target+task.ID, -1, nil, http.StatusOK, nil)
	o.do(t, "santosh", "GET", taskPath+"/"+stays.ID, -1, nil, http.StatusOK, nil)
	assertFile := func(ws string, want bool) {
		t.Helper()
		var list api.WorkstreamFiles
		o.do(t, "santosh", "GET", "/v1/workstreams/"+ws+"/files", -1, nil, http.StatusOK, &list)
		found := slices.ContainsFunc(list.Files, func(file api.WorkstreamFile) bool { return file.ID == fileID })
		if found != want {
			t.Fatalf("file present = %v, want %v", found, want)
		}
	}
	assertFile(to, true)
	assertFile(from, false)
	undo := map[string]string{"token": moved.Token}
	third := o.create(t, "santosh", api.WorkstreamNew{Name: "Third project"}).ID
	o.do(t, "santosh", "GET", path+"/preview?to="+third, -1, nil, http.StatusOK, &preview)
	var second api.ChatMoveResult
	o.do(t, "santosh", "POST", path, -1, api.ResourceMove{
		To: third, Include: api.MoveChatOnly, ExpectedFrom: to, Rev: preview.Rev,
	}, http.StatusOK, &second)
	o.do(t, "santosh", "POST", "/v1/conversation-moves/undo", -1, undo, http.StatusPreconditionFailed, nil)
	o.do(t, "santosh", "POST", "/v1/conversation-moves/undo", -1, api.ChatMoveUndo{Token: second.UndoToken}, http.StatusOK, nil)
	o.do(t, "abir", "POST", "/v1/conversation-moves/undo", -1, undo, http.StatusNotFound, nil)
	o.do(t, "santosh", "POST", "/v1/conversation-moves/undo", -1, undo, http.StatusOK, nil)
	o.do(t, "santosh", "GET", taskPath+"/"+task.ID, -1, nil, http.StatusOK, nil)
	o.do(t, "santosh", "GET", target+task.ID, -1, nil, http.StatusNotFound, nil)
	assertFile(to, false)
	assertFile(from, true)
	o.do(t, "santosh", "POST", "/v1/conversation-moves/undo", -1, undo, http.StatusNotFound, nil)

	o.do(t, "santosh", "GET", path+"/preview?to="+to, -1, nil, http.StatusOK, &preview)
	req["rev"] = preview.Rev
	o.do(t, "santosh", "POST", path, -1, req, http.StatusOK, &moved)
	_, err = o.h.config.Store.EditWorkstreamFiles(to, time.Now().UTC().Format(time.RFC3339Nano), func(files map[string]factory.WorkstreamFile) ([]string, bool, error) {
		file := files[fileID]
		file.UsedBy = []string{task.ID}
		files[fileID] = file
		return []string{fileID}, false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", "POST", "/v1/conversation-moves/undo", -1, api.ChatMoveUndo{Token: moved.Token}, http.StatusPreconditionFailed, nil)
	o.do(t, "santosh", "GET", target+task.ID, -1, nil, http.StatusOK, nil)
	assertFile(to, true)
	assertFile(from, false)
}

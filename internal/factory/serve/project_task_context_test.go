package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectTaskContextSharesAcceptedOverviewAndProtectsOtherDocuments(t *testing.T) {
	o := newWSOrg(t)
	o.serverMode(t, spaceRunner(0, nil))
	yes, no := true, false
	const accepted = "Build a browser game. No installation or sign-up."
	const restricted = "Unpublished financial notes."
	const legacy = "Older design discussion."
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Browser game", Purpose: "A playable prototype", Pages: []factory.WorkstreamPage{
		{Title: "Overview", Kind: "overview", BodyMD: accepted, ReadByJobs: &yes},
		{Title: "Staff notes", Kind: "page", BodyMD: restricted, ReadByJobs: &no},
		{Title: "Old notes", Kind: "page", BodyMD: legacy},
	}})
	path := "/v1/workstreams/" + ws.ID
	overview, staff, old := ws.Pages[0], ws.Pages[1], ws.Pages[2]
	o.do(t, "santosh", http.MethodPut, path+"/shares", -1, sharesPut(factory.Share{Kind: "person", ID: "abir", Role: "view"}), 200, &ws)
	for _, who := range []string{"santosh", "abir"} {
		var project api.Workstream
		o.do(t, who, http.MethodGet, path, -1, nil, 200, &project)
		if p := pageNamed(t, project, "Overview"); p.BodyMD != accepted || !taskPageShared(p) {
			t.Fatalf("%s read Overview %+v", who, p)
		}
		var read api.ProjectTaskContext
		o.do(t, who, http.MethodGet, path+"/task-context", -1, nil, 200, &read)
		want := []api.TaskContextPage{{ID: overview.ID, Title: "Overview", Markdown: accepted}}
		if !slices.Equal(read.Pages, want) {
			t.Fatalf("%s read task context %+v, want %+v", who, read.Pages, want)
		}
	}
	o.do(t, "mia", http.MethodGet, path+"/task-context", -1, nil, 404, nil)
	o.do(t, "abir", http.MethodPatch, path+"/pages/"+staff.ID, staff.Rev, api.PagePatch{ReadByJobs: &yes}, 403, nil)

	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the game instructions", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByPerson, ID: "santosh"}})
	door := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: task.ID}
	ctx := t.Context()
	packet, _ := o.h.taskPacket(ctx, door, task.ID, task.Title)
	if !strings.Contains(packet.projectContext, accepted) || strings.Contains(packet.message, accepted) ||
		strings.Contains(packet.modelText(), restricted) || strings.Contains(packet.modelText(), legacy) {
		t.Fatalf("unexpected task packet: %s", packet.modelText())
	}
	if _, err := door.call(ctx, o.h.projectTaskContext, http.MethodGet, path+"/task-context", nil, nil, -1); err == nil {
		t.Fatal("the project's task-context route allowed direct agent use")
	}

	var list api.WorkstreamFiles
	o.do(t, "santosh", http.MethodGet, path+"/files", -1, nil, 200, &list)
	fileID := func(pageID string) string {
		t.Helper()
		for _, f := range list.Files {
			if f.PageID == pageID {
				return f.ID
			}
		}
		t.Fatalf("no file for page %s", pageID)
		return ""
	}
	readFile := func(id string) (string, error) {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"file": id})
		return door.Work(ctx, "ws_file_read", args)
	}
	if file, err := readFile(fileID(staff.ID)); err == nil {
		t.Fatalf("task read a restricted document: %s", file)
	}
	if file, err := readFile(fileID(old.ID)); err != nil || !strings.Contains(file, legacy) {
		t.Fatalf("legacy direct file read changed: %s, %v", file, err)
	}
	var shortcut api.WorkstreamFile
	o.do(t, "santosh", http.MethodPost, path+"/files", -1, api.FileNew{Kind: factory.FileShortcut, Target: &factory.FileTarget{WS: ws.ID, File: fileID(staff.ID)}}, 201, &shortcut)
	if file, err := readFile(shortcut.ID); err == nil && strings.Contains(file, restricted) {
		t.Fatalf("task read a restricted document through a shortcut: %s", file)
	}
	if _, err := o.h.retryFiles(&taskRetryQuote{ws: ws.ID, input: api.TaskRetry{FileIDs: []string{fileID(staff.ID)}}}); err == nil {
		t.Fatal("retry accepted an explicitly restricted document")
	}

	// An older client may rewrite the page list without the new field.
	staff.ReadByJobs = nil
	o.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &ws)
	o.do(t, "santosh", http.MethodPatch, path, ws.Rev, api.WorkstreamPatch{Pages: &[]factory.WorkstreamPage{overview, staff, old}}, 200, &ws)
	if !taskPageRestricted(pageNamed(t, ws, "Staff notes")) {
		t.Fatal("a whole-project save lost the page's read restriction")
	}

	overview = pageNamed(t, ws, "Overview")
	sharedHistory, err := door.ProjectSourceSessionKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	o.do(t, "santosh", http.MethodPatch, path+"/pages/"+overview.ID, overview.Rev, api.PagePatch{ReadByJobs: &no}, 200, &ws)
	changed := pageNamed(t, ws, "Overview")
	if !taskPageRestricted(changed) || changed.BodyMD != accepted {
		t.Fatalf("restricting Overview changed its words or lost its setting: %+v", changed)
	}
	if file, err := readFile(fileID(overview.ID)); err == nil {
		t.Fatalf("task read Overview after its permission was removed: %s", file)
	}
	if restrictedHistory, err := door.ProjectSourceSessionKey(ctx); err != nil || restrictedHistory == sharedHistory {
		t.Fatalf("task kept using the transcript from before sharing was revoked: %q, %v", restrictedHistory, err)
	}
	o.do(t, "santosh", http.MethodPatch, path+"/pages/"+overview.ID, overview.Rev, api.PagePatch{ReadByJobs: &yes}, 412, nil)
	o.do(t, "santosh", http.MethodPatch, path+"/pages/"+overview.ID, changed.Rev, api.PagePatch{ReadByJobs: &yes}, 200, &ws)

	// A restrictive project policy still wins over the page's explicit yes.
	scope := factory.AgentReadScope{FileIDs: []string{fileID(staff.ID)}, RepositoryIDs: []string{}, CollectionIDs: []string{}}
	o.do(t, "santosh", http.MethodPut, path+"/agent-read-scope", ws.Rev, map[string]any{"scope": scope}, 200, nil)
	var read api.ProjectTaskContext
	o.do(t, "abir", http.MethodGet, path+"/task-context", -1, nil, 200, &read)
	if read.Pages == nil || len(read.Pages) != 0 {
		t.Fatalf("project restriction returned %+v", read.Pages)
	}
	packet, _ = o.h.taskPacket(ctx, door, task.ID, task.Title)
	if strings.Contains(packet.modelText(), accepted) || strings.Contains(packet.modelText(), restricted) {
		t.Fatalf("project restriction allowed protected words: %s", packet.modelText())
	}
}

func TestTaskResumeKeepsHistoryScopedAfterLastRestrictedPageIsDeleted(t *testing.T) {
	o := newWSOrg(t)
	turns := make(chan AgentTurn, 1)
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		turns <- turn
		<-ctx.Done()
		return AgentTurnEnd{}, ctx.Err()
	})
	yes, no := true, false
	project := o.create(t, "santosh", api.WorkstreamNew{Name: "Browser game", Pages: []factory.WorkstreamPage{
		{Title: "Overview", Kind: "overview", BodyMD: "Task checklist.", ReadByJobs: &yes},
	}})
	path := "/v1/workstreams/" + project.ID
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Check the game controls", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	door := &agentDoor{h: o.h, id: project.ID, asker: "santosh", runTask: task.ID}
	taskArgs, _ := json.Marshal(map[string]string{"task": task.ID, "state": "running"})
	if _, err := door.Work(t.Context(), "ws_task_update", taskArgs); err != nil {
		t.Fatal(err)
	}
	task, err := door.task(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	ws, _, err := o.st.Workstream(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	nextRun := func() AgentTurn {
		t.Helper()
		select {
		case turn := <-turns:
			if !o.h.stopTaskTurn(ws.ID, task.ID) {
				t.Fatal("could not stop the probe run")
			}
			o.settle()
			if turn.SourceScopeKey == nil || turn.SourceAllowlisted {
				t.Fatal("the task run lacks a history key or treats page sharing as a source allowlist")
			}
			return turn
		case <-time.After(5 * time.Second):
			t.Fatal("the task did not reach its runner")
			return AgentTurn{}
		}
	}
	if err := o.h.runTaskTurn(ws, task, "santosh", "Start."); err != nil {
		t.Fatal(err)
	}
	if first := nextRun(); *first.SourceScopeKey != "" {
		t.Fatal("a task with no restrictions did not use its ordinary history")
	}
	history := func() string {
		t.Helper()
		key, err := door.ProjectSourceSessionKey(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	patchPage := func(patch api.PagePatch) {
		t.Helper()
		page := project.Pages[0]
		o.do(t, "santosh", http.MethodPatch, path+"/pages/"+page.ID, page.Rev, patch, 200, &project)
	}
	patchPage(api.PagePatch{ReadByJobs: &no})
	firstRestricted := history()
	if firstRestricted == "" {
		t.Fatal("restricting the page kept the legacy history")
	}
	title := "Renamed checklist"
	patchPage(api.PagePatch{Title: &title})
	if got := history(); got != firstRestricted {
		t.Fatal("an ordinary title edit changed the task history scope")
	}
	patchPage(api.PagePatch{ReadByJobs: &yes})
	reallowed := history()
	if reallowed == "" || reallowed == firstRestricted {
		t.Fatal("reallowing the last page reopened an earlier history")
	}
	patchPage(api.PagePatch{ReadByJobs: &no})
	restrictedAgain := history()
	if restrictedAgain == "" || restrictedAgain == reallowed || restrictedAgain == firstRestricted {
		t.Fatal("restricting the page again reopened an earlier history")
	}
	o.do(t, "santosh", http.MethodDelete, path+"/pages/"+project.Pages[0].ID, -1, nil, 200, &project)
	if len(project.Pages) != 0 {
		t.Fatal("the last restricted page is still present")
	}
	deleted := history()
	if deleted == "" || deleted == restrictedAgain || deleted == reallowed || deleted == firstRestricted {
		t.Fatal("deleting the last restricted page reopened an earlier history")
	}
	o.h.resumeTaskRun(ws, task, "santosh", "Keep going.", "")
	if resumed := nextRun(); *resumed.SourceScopeKey != deleted {
		t.Fatal("the resumed task did not use the deletion's history generation")
	}

	scope := factory.AgentReadScope{FileIDs: []string{}, RepositoryIDs: []string{}, CollectionIDs: []string{}}
	run := AgentTurn{Door: libraryDoor{door}, Skills: []api.OrgSkill{{OrgSkillSummary: api.OrgSkillSummary{Name: "Review checklist"}}}}
	if _, err := stampAgentSourceScope(&run); err != nil || run.SourceAllowlisted || len(run.Skills) != 1 {
		t.Fatalf("page-only restrictions discarded a skill: %+v (%v)", run.Skills, err)
	}
	o.do(t, "santosh", http.MethodPut, path+"/agent-read-scope", project.Rev, map[string]any{"scope": scope}, 200, nil)
	if _, err := stampAgentSourceScope(&run); err != nil || !run.SourceAllowlisted || len(run.Skills) != 0 {
		t.Fatalf("an explicit allowlist did not restrict skills: %+v (%v)", run.Skills, err)
	}
}

func TestRetryRechecksSharedTaskContextAfterAdmission(t *testing.T) {
	o := newWSOrg(t)
	yes := true
	const words = "Ship a browser prototype."
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Browser game", Pages: []factory.WorkstreamPage{
		{Title: "Overview", Kind: "overview", BodyMD: words, ReadByJobs: &yes},
	}})
	path := "/v1/workstreams/" + ws.ID
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the instructions", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	ctx := t.Context()
	stored, found, err := o.h.config.Store.Workstream(ws.ID)
	if err != nil || !found {
		t.Fatalf("read project: found=%v (%v)", found, err)
	}
	q := taskRetryQuote{ws: ws.ID, person: "santosh"}
	packet, err := o.h.retryPacket(ctx, stored, task, &q)
	if err != nil || !strings.Contains(packet.modelText(), words) {
		t.Fatalf("the approved packet did not contain the shared page: %s (%v)", packet.modelText(), err)
	}
	var list api.WorkstreamFiles
	o.do(t, "santosh", http.MethodGet, path+"/files", -1, nil, 200, &list)
	if len(list.Files) != 1 {
		t.Fatalf("files = %+v", list.Files)
	}
	run := pendingRun{ws: stored, task: task, starter: "santosh", retryPacket: packet, retryScopeKey: q.sourceScopeKey}
	door := &agentDoor{h: o.h, id: ws.ID, asker: run.starter, runTask: task.ID}
	if _, err := o.h.verifyRetryPacket(ctx, door, run); err != nil {
		t.Fatalf("unchanged approved packet refused: %v", err)
	}
	o.do(t, "santosh", http.MethodDelete, path+"/files/"+list.Files[0].ID, -1, nil, 200, nil)
	var fresh api.Workstream
	o.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &fresh)
	if fresh.Rev != stored.Rev {
		t.Fatal("removing the document unexpectedly changed the project revision")
	}
	if _, err := o.h.verifyRetryPacket(ctx, door, run); !errors.Is(err, errRetryQuote) {
		t.Fatalf("replayed the removed document with unchanged project rev: %v", err)
	}
}

package serve

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// workDoor is session.WorkstreamWorkDoor, spelled here so this package does
// not import the engine's conversation machinery.
type workDoor interface {
	Work(ctx context.Context, tool string, args json.RawMessage) (string, error)
}

// THE SERVER'S AGENT KEEPS WORK AS TASKS (L1 F1). Its door answers the ws_*
// tools through the routes a person's client uses, as the person who asked:
// tasks it makes are owned by them and done by Afi, it changes only work an
// agent does, its lines on a thread are Afi's, and the workstream's rules
// (owner, rev, who changes what) are the routes' own.
func TestServerAgentKeepsWorkAsTasks(t *testing.T) {
	o := newWSOrg(t)
	webhook, _, _, _ := o.orgScene(t)
	var page api.Workstream
	o.do(t, "abir", "POST", "/v1/workstreams/"+webhook.ID+"/pages", -1, api.PageNew{Title: "Plan"}, 201, &page)

	var steps []string
	work := func(ctx context.Context, d workDoor, tool, args string) map[string]any {
		t.Helper()
		line, err := d.Work(ctx, tool, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s %s: %v", tool, args, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("%s answered %q", tool, line)
		}
		return out
	}
	refused := func(ctx context.Context, d workDoor, tool, args, want string) {
		t.Helper()
		if line, err := d.Work(ctx, tool, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s %s = %q, %v; want a refusal saying %q", tool, args, line, err, want)
		}
	}
	o.serverMode(t, func(ctx context.Context, turn AgentTurn) (AgentTurnEnd, error) {
		if turn.Task != nil {
			// An answered Ask puts Afi back to work on its task in a run of
			// its own; this scene is the person's turn alone.
			return AgentTurnEnd{}, nil
		}
		d, ok := turn.Door.(workDoor)
		if !ok {
			t.Fatal("the server's door does not answer the ws_* tools")
		}
		created := work(ctx, d, "ws_task_create", `{"title":"Parser reads unicode fractions","request":"Make ½ parse.","goal":"Ship it right","deliverable":"A document in Files","acceptance":["Covers the change","Plain words"]}`)
		made := created["task"].(map[string]any)
		id := made["id"].(string)
		// The sentence the model repeats names the task, never its id (live2 E6 F11).
		if said, _ := created["said"].(string); !strings.Contains(said, "Parser reads unicode fractions") || strings.Contains(said, id) {
			t.Errorf("ws_task_create said %q", said)
		}
		refused(ctx, d, "ws_task_create", `{"title":"x","request":"y","owner":"everyone"}`, "A task needs one person as owner")
		person := work(ctx, d, "ws_task_create", `{"title":"Release notes","request":"Write them.","owner":"santosh","done_by":"person"}`)["task"].(map[string]any)
		refused(ctx, d, "ws_task_create", `{"title":"x","request":"y","owner":"nobody-here"}`, "not someone in this workstream")
		refused(ctx, d, "ws_task_create", `{"title":"x","request":"y","done_by":"factory"}`, "Factory job")
		refused(ctx, d, "ws_task_update", `{"task":"`+person["id"].(string)+`","state":"done"}`, "not by you")
		refused(ctx, d, "ws_task_update", `{"task":"`+id+`","rev":99,"title":"z"}`, "changed since you read it")
		refused(ctx, d, "ws_task_comment", `{"task":"`+id+`","kind":"offer","text":"I can"}`, "for_event")
		asked := work(ctx, d, "ws_task_update", `{"task":"`+id+`","ask":{"title":"Which glyphs?","options":[{"label":"All"},{"label":"Common","recommended":true},{"label":"None","recommended":true}]},"request_note":"mia asked to keep it small"}`)
		if asked["task"].(map[string]any)["state"] != factory.TaskNeeds {
			t.Errorf("an Ask leaves the task %v", asked["task"])
		}
		work(ctx, d, "ws_task_comment", `{"task":"`+id+`","text":"Started on the tables."}`)
		list := work(ctx, d, "ws_tasks", `{"mine":true}`)["tasks"].([]any)
		if len(list) != 1 {
			t.Errorf("mine lists %v", list)
		}
		whole := work(ctx, d, "ws_tasks", `{"task":"`+id+`"}`)
		steps = append(steps, id)
		for _, e := range whole["events"].([]any) {
			ev := e.(map[string]any)
			if by := ev["by"].(map[string]any); by["kind"] != "afi" {
				t.Errorf("a line by %v on the thread", by)
			}
		}

		// Files: it makes a document, rewrites its own, suggests on abir's.
		doc := work(ctx, d, "ws_file_create", `{"name":"Fraction table","markdown":"½ ¼"}`)["file"].(map[string]any)
		if doc["you_may_rewrite"] != true {
			t.Errorf("its own document %v", doc)
		}
		work(ctx, d, "ws_file_create", `{"name":"x","file":"`+doc["id"].(string)+`","markdown":"½ ¼ ¾"}`)
		files := work(ctx, d, "ws_files", `{}`)["files"].([]any)
		var plan map[string]any
		for _, f := range files {
			if f.(map[string]any)["name"] == "Plan" {
				plan = f.(map[string]any)
			}
		}
		if plan == nil || plan["you_may_rewrite"] != false {
			t.Fatalf("abir's Plan in %v", files)
		}
		refused(ctx, d, "ws_file_create", `{"name":"x","file":"`+plan["id"].(string)+`","markdown":"mine now"}`, "only by suggestion")
		read := work(ctx, d, "ws_file_read", `{"file":"`+plan["id"].(string)+`"}`)
		refused(ctx, d, "ws_file_suggest", `{"file":"`+plan["id"].(string)+`","base_version":1,"why":"w","edits":[{"find":"nothing like this","replace":"x"}]}`, "not in the document")
		_ = read
		return AgentTurnEnd{}, nil
	})
	o.do(t, "mia", "POST", "/v1/workstreams/"+webhook.ID+"/agent/messages", -1, api.AgentMessageNew{Text: "Make tasks."}, 202, nil)
	o.settle()

	var tasks api.WorkstreamTasks
	o.do(t, "abir", "GET", "/v1/workstreams/"+webhook.ID+"/tasks", -1, nil, 200, &tasks)
	if len(tasks.Tasks) != 2 {
		t.Fatalf("abir sees %d tasks", len(tasks.Tasks))
	}
	afi := tasks.Tasks[0]
	if afi.Owner.ID != "mia" || afi.DoneBy.Kind != "afi" || afi.CreatedBy.ID != "mia" || afi.CameFrom.Name != "Afi" {
		t.Fatalf("Afi's task %+v", afi)
	}
	if afi.Ask == nil || afi.Ask.Options[0].Label != "Common" || !afi.Ask.Options[0].Recommended || afi.Ask.Options[1].Recommended || afi.Ask.Options[2].Recommended {
		t.Fatalf("the Ask %+v", afi.Ask)
	}
	if p := tasks.Tasks[1]; p.Owner.ID != "santosh" || p.DoneBy.Kind != "person" || p.DoneBy.ID != "santosh" {
		t.Fatalf("the person task %+v", p)
	}
	var events api.WorkstreamTaskEvents
	o.do(t, "abir", "GET", "/v1/workstreams/"+webhook.ID+"/tasks/"+afi.ID+"/events", -1, nil, 200, &events)
	kinds := []string{}
	for _, e := range events.Events {
		kinds = append(kinds, e.Kind)
	}
	if !strings.Contains(strings.Join(kinds, " "), "request_note") || !strings.Contains(strings.Join(kinds, " "), "comment") {
		t.Fatalf("the thread %v", kinds)
	}
	// Only the owner answers the Ask: abir may not, mia may.
	o.do(t, "abir", "POST", "/v1/workstreams/"+webhook.ID+"/tasks/"+afi.ID+"/answer", -1, api.TaskAnswer{Option: "o1"}, 403, nil)
	o.do(t, "mia", "POST", "/v1/workstreams/"+webhook.ID+"/tasks/"+afi.ID+"/answer", -1, api.TaskAnswer{Option: "o1"}, 200, nil)
}

// A PERSON WHO MAY NOT EDIT CANNOT WRITE THROUGH THE AGENT. Rights are the
// asker's, read again on every call.
func TestServerAgentWritesNoTaskForSomeoneWhoLostEdit(t *testing.T) {
	o := newWSOrg(t)
	_, launch, _, _ := o.orgScene(t)
	d := &agentDoor{h: o.h, id: launch.ID, asker: "abir"}
	if _, err := d.Work(context.Background(), "ws_task_create", json.RawMessage(`{"title":"x","request":"y","goal":"Ship it right","deliverable":"A document in Files","acceptance":["Covers the change","Plain words"]}`)); err == nil {
		t.Fatal("abir, who cannot see Launch plan, made a task in it through the agent")
	}
}

// AN UPLOAD IS READ THROUGH ITS FILE (solo-sheets F1). ws_file_read answers a
// text upload's words, a long one in parts, and says a picture has no words,
// so the agent never goes looking for the bytes on disk.
func TestServerAgentReadsAnUploadedTextFile(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Sheets"})
	path := "/v1/workstreams/" + ws.ID + "/files"
	upload := func(name, mime string, data []byte) string {
		var f api.WorkstreamFile
		o.do(t, "santosh", "POST", path, -1, api.FileNew{Kind: "upload", Name: name, Mime: mime, Data: data}, 201, &f)
		return f.ID
	}
	d := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
	read := func(args string) map[string]any {
		t.Helper()
		line, err := d.Work(context.Background(), "ws_file_read", json.RawMessage(args))
		if err != nil {
			t.Fatalf("ws_file_read %s: %v", args, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("ws_file_read answered %q", line)
		}
		return out
	}

	contract := upload("CONTRACT.md", "text/markdown", []byte("# Contract\n\nOne row, one writer."))
	if got := read(`{"file":"` + contract + `"}`); got["text"] != "# Contract\n\nOne row, one writer." || got["more_from"] != nil {
		t.Fatalf("a text upload reads %v", got)
	}

	long := strings.Repeat("é", 60<<10)
	big := upload("notes.txt", "text/plain", []byte(long))
	first := read(`{"file":"` + big + `"}`)
	on, ok := first["more_from"].(float64)
	if !ok || !strings.Contains(first["said"].(string), "from") {
		t.Fatalf("a long upload's first read %v", first["said"])
	}
	rest := read(`{"file":"` + big + `","from":` + strconv.Itoa(int(on)) + `}`)
	if first["text"].(string)+rest["text"].(string) != long {
		t.Fatal("the two reads of a long upload do not make the whole")
	}

	pic := read(`{"file":"` + upload("look.png", "image/png", []byte{0x89, 'P', 'N', 'G', 0, 0, 0xff}) + `"}`)
	if pic["text"] != nil || !strings.Contains(pic["said"].(string), "Do not look for it on disk") {
		t.Fatalf("a picture reads %v", pic)
	}
}

// AN AGENT'S SUGGESTION IS ONE PEOPLE CAN SEE (live2 E3 F1). ws_file_suggest
// on a person's document lands in the workstream's suggestions, where every
// client draws it on the page with Keep and Drop, with each edit's exact
// words; it is never kept as a page version nobody is shown, and the page's
// words do not change until someone keeps it.
func TestServerAgentSuggestionIsInTheWorkstreamsSuggestions(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	var doc api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/files", -1, api.FileNew{Kind: "document", Name: "Onboarding research", BodyMD: "Default servings to 4.\n\nAsk for allergies."}, 201, &doc)
	d := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
	line, err := d.Work(context.Background(), "ws_file_suggest", json.RawMessage(`{"file":"`+doc.ID+`","base_version":`+strconv.Itoa(doc.Rev)+`,"why":"Smaller households","edits":[{"find":"servings to 4","replace":"servings to 2","why":"Most households are two"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(line, "Onboarding research") || strings.Contains(line, "version") {
		t.Errorf("ws_file_suggest said %s", line)
	}
	var list struct {
		Suggestions []struct {
			PageID string `json:"page_id"`
			Why    string `json:"why"`
			Agent  bool   `json:"agent"`
			By     string `json:"by"`
			Edits  []struct {
				ID, Find, Replace, Why, State string
			} `json:"edits"`
		} `json:"suggestions"`
	}
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/suggestions?page="+doc.PageID, -1, nil, 200, &list)
	if len(list.Suggestions) != 1 {
		t.Fatalf("the workstream's suggestions are %+v", list)
	}
	s := list.Suggestions[0]
	if s.PageID != doc.PageID || !s.Agent || s.By != "santosh" || s.Why != "Smaller households" || len(s.Edits) != 1 {
		t.Fatalf("the suggestion %+v", s)
	}
	if e := s.Edits[0]; e.ID != "e1" || e.Find != "servings to 4" || e.Replace != "servings to 2" || e.Why != "Most households are two" || e.State != "proposed" {
		t.Fatalf("its edit %+v", e)
	}
	var versions api.PageVersions
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/pages/"+doc.PageID+"/versions", -1, nil, 200, &versions)
	for _, v := range versions.Versions {
		if v.Reason == versionReasonKept {
			t.Fatalf("the suggestion was kept as a hidden version %+v", v)
		}
	}
	var after api.Workstream
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID, -1, nil, 200, &after)
	if p := pageNamed(t, after, "Onboarding research"); !strings.Contains(p.BodyMD, "servings to 4") {
		t.Fatalf("the suggestion changed the page: %q", p.BodyMD)
	}
}

// A TASK IS A FULL WORK ITEM (org-space DESIGN §5, lane L2). A task's run
// stamps what it makes as made by the task and what it reads as used by it, and
// the agent makes a checklist on create and ticks it by id.
func TestServerAgentTaskRunLinksItsFilesAndTicksItsChecklist(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	chat := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
	work := func(d *agentDoor, tool, args string) map[string]any {
		t.Helper()
		line, err := d.Work(context.Background(), tool, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s %s: %v", tool, args, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("%s answered %q", tool, line)
		}
		return out
	}
	made := work(chat, "ws_task_create", `{"title":"Draft the launch post","request":"A post for Friday","checklist":["Outline","First draft"],"goal":"Announce the launch","deliverable":"A post in Files","acceptance":["Names the date","Under 100 words"]}`)
	task := made["task"].(map[string]any)
	id := task["id"].(string)
	list, _ := task["checklist"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["id"] != "c1" {
		t.Fatalf("the task's checklist reads %v", task["checklist"])
	}
	var notes api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/files", -1, api.FileNew{Kind: "document", Name: "Interview notes", BodyMD: "Five people."}, 201, &notes)

	run := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: id}
	work(run, "ws_file_read", `{"file":"`+notes.ID+`"}`)
	draft := work(run, "ws_file_create", `{"name":"Launch post","markdown":"Hello."}`)["file"].(map[string]any)
	ticked := work(run, "ws_task_update", `{"task":"`+id+`","checklist_done":["c1"]}`)["task"].(map[string]any)
	if c := ticked["checklist"].([]any); c[0].(map[string]any)["done"] != true || c[1].(map[string]any)["done"] != nil {
		t.Fatalf("ticked checklist %v", c)
	}
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+id+`","checklist_done":["c7"]}`)); err == nil {
		t.Fatal("a line that is not on the checklist was ticked")
	}

	files, err := o.h.config.Store.WorkstreamFiles(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := files[notes.ID].UsedBy; !slices.Equal(got, []string{id}) {
		t.Fatalf("the notes the run read are used by %v", got)
	}
	if got := files[draft["id"].(string)].FromTask; got != id {
		t.Fatalf("the post the run made is from %q", got)
	}
	// A chat that is not a task's run links nothing by itself.
	other := work(chat, "ws_file_create", `{"name":"Scratch","markdown":"x"}`)["file"].(map[string]any)
	work(chat, "ws_file_read", `{"file":"`+other["id"].(string)+`"}`)
	files, _ = o.h.config.Store.WorkstreamFiles(ws.ID)
	if f := files[other["id"].(string)]; f.FromTask != "" || len(f.UsedBy) != 0 {
		t.Fatalf("a chat's file was linked to a task: %+v", f)
	}
}

// ONE CURRENT RESULT A TASK (walkthrough #60): a Send back made a second
// document with the first one's name. A task's run that makes a document under
// a name the task already made rewrites it; a person-edited one is refused
// with the way to change it, and a document no task made is not touched.
func TestATaskRunRewritesItsOwnDocumentOfTheSameName(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	chat := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
	work := func(d *agentDoor, tool, args string) map[string]any {
		t.Helper()
		line, err := d.Work(context.Background(), tool, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s %s: %v", tool, args, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("%s answered %q", tool, line)
		}
		return out
	}
	id := work(chat, "ws_task_create", `{"title":"Write the recommendation","request":"One page","goal":"Pick a tool","deliverable":"A one-page recommendation in Files","acceptance":["Names one tool","Says why"]}`)["task"].(map[string]any)["id"].(string)
	run := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: id}
	first := work(run, "ws_file_create", `{"name":"Recommendation","markdown":"Stub."}`)["file"].(map[string]any)
	again := work(run, "ws_file_create", `{"name":" recommendation ","markdown":"# Recommendation\n\nNotion, for its sharing."}`)
	if again["file"].(map[string]any)["id"] != first["id"] || !strings.Contains(again["said"].(string), "Rewrote") {
		t.Fatalf("the second make answered %v", again)
	}
	files, err := o.h.config.Store.WorkstreamFiles(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, f := range files {
		if strings.EqualFold(f.Name, "Recommendation") && f.DeletedAt == nil {
			named++
		}
	}
	if named != 1 {
		t.Fatalf("%d documents named Recommendation", named)
	}
	w, _, err := o.h.config.Store.Workstream(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	if page, ok := pageOf(w, files[first["id"].(string)].PageID); !ok || !strings.Contains(page.BodyMD, "Notion, for its sharing.") {
		t.Fatalf("the document reads %q", page.BodyMD)
	}

	var notes api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/files", -1, api.FileNew{Kind: "document", Name: "Notes", BodyMD: "Mine.", FromTask: id}, 201, &notes)
	if _, err := run.Work(context.Background(), "ws_file_create", json.RawMessage(`{"name":"Notes","markdown":"Rewritten."}`)); err == nil || !strings.Contains(err.Error(), "ws_file_suggest") {
		t.Fatalf("a person's document of the same name: %v", err)
	}
	other := work(chat, "ws_file_create", `{"name":"Recommendation","markdown":"A chat's own."}`)["file"].(map[string]any)
	if other["id"] == first["id"] {
		t.Fatal("a chat that is no task's run rewrote the task's document")
	}
}

// A RUN WRITES FOR ITS OWN TASK (review of PR 3170): ws_file_create took the
// from_task Afi gave first, so one task's run could file its words as another
// task's result or rewrite another task's document. It rewrites only its own
// task's documents and the ones its brief names; a chat still names the task
// it works for.
func TestATaskRunWritesOnlyItsOwnTasksDocuments(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	chat := &agentDoor{h: o.h, id: ws.ID, asker: "santosh"}
	work := func(d *agentDoor, tool, args string) map[string]any {
		t.Helper()
		line, err := d.Work(context.Background(), tool, json.RawMessage(args))
		if err != nil {
			t.Fatalf("%s %s: %v", tool, args, err)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(line), &out); err != nil {
			t.Fatalf("%s answered %q", tool, line)
		}
		return out
	}
	newTask := func(title string) string {
		return work(chat, "ws_task_create", `{"title":"`+title+`","request":"One page","goal":"Pick a tool","deliverable":"A page in Files","acceptance":["Names one tool","Says why"]}`)["task"].(map[string]any)["id"].(string)
	}
	mine, theirs := newTask("Write the recommendation"), newTask("Write the pricing note")
	// A chat files a document for the task its person names.
	pricing := work(chat, "ws_file_create", `{"name":"Pricing","markdown":"Theirs.","from_task":"`+theirs+`"}`)["file"].(map[string]any)["id"].(string)

	run := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: mine}
	if _, err := run.Work(context.Background(), "ws_file_create", json.RawMessage(`{"name":"Pricing","markdown":"Overwritten.","from_task":"`+theirs+`"}`)); err == nil || !strings.Contains(err.Error(), "own task") {
		t.Fatalf("a run filed a document for another task: %v", err)
	}
	if _, err := run.Work(context.Background(), "ws_file_create", json.RawMessage(`{"file":"`+pricing+`","markdown":"Overwritten."}`)); err == nil || !strings.Contains(err.Error(), "ws_file_suggest") {
		t.Fatalf("a run rewrote another task's document: %v", err)
	}
	own := work(run, "ws_file_create", `{"name":"Recommendation","markdown":"Stub.","from_task":"`+mine+`"}`)["file"].(map[string]any)["id"].(string)
	work(run, "ws_file_create", `{"file":"`+own+`","markdown":"Notion."}`)
	files, err := o.h.config.Store.WorkstreamFiles(ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	w, _, _ := o.h.config.Store.Workstream(ws.ID)
	if page, _ := pageOf(w, files[pricing].PageID); !strings.Contains(page.BodyMD, "Theirs.") {
		t.Fatalf("the other task's document reads %q", page.BodyMD)
	}
	if files[own].FromTask != mine {
		t.Fatalf("the run's own document is from %q", files[own].FromTask)
	}

	// A document its brief names is one its person pointed it at.
	var task factory.WorkstreamTask
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/tasks/"+mine, -1, nil, 200, &task)
	brief := *task.Brief
	brief.Inputs = append(brief.Inputs, factory.TaskBriefInput{Kind: factory.TaskInputFile, ID: pricing})
	o.do(t, "santosh", "PATCH", "/v1/workstreams/"+ws.ID+"/tasks/"+mine, task.Rev, map[string]any{"brief": brief}, 200, nil)
	work(run, "ws_file_create", `{"file":"`+pricing+`","markdown":"Updated as asked."}`)
}

func TestWorkstreamPageReadMarksTaskUses(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	var notes api.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+ws.ID+"/files", -1, api.FileNew{Kind: "document", Name: "Notes", BodyMD: "Inputs"}, 201, &notes)
	run := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: "task1"}
	run.ReadPages(context.Background(), []string{notes.PageID})
	var list api.WorkstreamFiles
	o.do(t, "santosh", "GET", "/v1/workstreams/"+ws.ID+"/files", -1, nil, 200, &list)
	if got := fileNamed(t, list.Files, "Notes").UsedBy; !slices.Equal(got, []string{"task1"}) {
		t.Fatalf("Uses = %v", got)
	}
}

// AN ASK CARRIES THE WORDS IT CAME FROM. ws_task_update offers ask.quote, so
// the server door takes it: trimmed, dropped with no words, and checked as
// the store checks every Ask (at most 600 characters, from one of the seven
// places, its time RFC 3339).
func TestAnAgentsAskKeepsTheQuoteItCameFrom(t *testing.T) {
	o, path := taskOrg(t, "edit")
	ws := strings.TrimPrefix(path, "/v1/workstreams/")
	task := o.task(t, "santosh", path, api.TaskCreate{Title: "Venue shortlist", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	d := &agentDoor{h: o.h, id: ws, asker: "santosh"}
	ask := func(quote string) error {
		_, err := d.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+task.ID+`","ask":{"title":"Which room?","options":[{"label":"The hall"}],"quote":`+quote+`}}`))
		return err
	}
	if err := ask(`{"text":"  Somewhere with a garden ","kind":" chat ","by":" Maya ","name":"Party plans","id":"c9","at":" 2026-12-01T10:00:00Z "}`); err != nil {
		t.Fatalf("an Ask with its quote: %v", err)
	}
	got := o.one(t, path, task.ID)
	want := factory.TaskAskQuote{Text: "Somewhere with a garden", Kind: "chat", By: "Maya", Name: "Party plans", ID: "c9", At: "2026-12-01T10:00:00Z"}
	if got.Ask == nil || got.Ask.Quote == nil || *got.Ask.Quote != want {
		t.Fatalf("the Ask kept %+v, want quote %+v", got.Ask, want)
	}
	if err := ask(`{"text":"   ","kind":"chat"}`); err != nil {
		t.Fatalf("an Ask with an empty quote: %v", err)
	}
	if got := o.one(t, path, task.ID); got.Ask == nil || got.Ask.Quote != nil {
		t.Fatalf("an empty quote was kept: %+v", got.Ask)
	}
	for quote, says := range map[string]string{
		`{"text":"` + strings.Repeat("a", 601) + `","kind":"chat"}`: "at most 600 characters",
		`{"text":"x","kind":"rumour"}`:                              "a quote comes from one of",
		`{"text":"x","kind":"chat","at":"yesterday"}`:               "RFC 3339",
	} {
		if err := ask(quote); err == nil || !strings.Contains(err.Error(), says) {
			t.Fatalf("quote %s: %v; want a refusal saying %q", quote, err, says)
		}
	}
}

// AFI'S FINISHED WORK WAITS FOR ITS OWNER (design note Fix 2, walkthrough
// #47): in a project of more than one person, a run's done is the owner's
// review, with what it made and the brief's acceptance lines beside it, and
// what waits on the task stays waiting. Accept makes it done and releases it.
func TestAfisDoneWaitsForItsOwnersAcceptInASharedProject(t *testing.T) {
	o, path := taskOrg(t, "edit")
	wsID := strings.TrimPrefix(path, "/v1/workstreams/")
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	compare := o.task(t, "santosh", path, api.TaskCreate{Title: "Compare the tools", DoneBy: afi,
		Brief: &factory.TaskBrief{Goal: "Pick a note tool", Deliverable: "A comparison in Files", Acceptance: []string{"Covers pricing"}}})
	write := o.task(t, "santosh", path, api.TaskCreate{Title: "Write it up", DoneBy: afi, WaitingOn: []string{compare.ID}})
	run := &agentDoor{h: o.h, id: wsID, asker: "santosh", runTask: compare.ID}
	doc := agentWork(t, run, "ws_file_create", `{"name":"Comparison","markdown":"Notion wins on sharing."}`)["file"].(map[string]any)["id"].(string)
	said := agentWork(t, run, "ws_task_update", `{"task":"`+compare.ID+`","state":"done","handoff":"Notion wins on sharing.","results":[{"file":"`+doc+`"}]}`)["said"].(string)
	if !strings.Contains(said, "waits for") {
		t.Fatalf("the run was told %q", said)
	}
	got := taskIn(t, o, path, compare.ID)
	if got.State != factory.TaskNeeds || got.Ask == nil || !factory.IsReviewAsk(*got.Ask) {
		t.Fatalf("the finished task is %s with %+v", got.State, got.Ask)
	}
	if !slices.Equal(got.Ask.Files, []string{doc}) || !strings.Contains(got.Ask.Detail, "Covers pricing") || got.Handoff != "Notion wins on sharing." {
		t.Fatalf("the review reads %+v, hand-off %q", got.Ask, got.Handoff)
	}
	if w := taskIn(t, o, path, write.ID); w.State != factory.TaskUpNext || threadSays(t, o, path, write.ID, "Ready to start") {
		t.Fatalf("what waits on it was released before the review: %s", w.State)
	}
	// Neither Afi saying done again nor an editor's plain done skips the
	// review: only the owner's Accept is done.
	if _, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+compare.ID+`","state":"done"}`)); err == nil {
		t.Fatal("Afi's second done skipped the review")
	}
	o.do(t, "abir", "PATCH", path+"/tasks/"+compare.ID, got.Rev, map[string]any{"state": "done"}, 403, nil)
	o.do(t, "santosh", "PATCH", path+"/tasks/"+compare.ID, got.Rev, map[string]any{"state": "done"}, 403, nil)
	if again := taskIn(t, o, path, compare.ID); again.State != factory.TaskNeeds || again.Ask == nil || !factory.IsReviewAsk(*again.Ask) {
		t.Fatalf("after the refused dones the task is %s with %+v", again.State, again.Ask)
	}
	o.do(t, "abir", "POST", path+"/tasks/"+compare.ID+"/answer", -1, api.TaskAnswer{Ask: got.Ask.ID, Option: factory.ReviewAccept}, 403, nil)
	var answered api.WorkstreamTask
	o.do(t, "santosh", "POST", path+"/tasks/"+compare.ID+"/answer", -1, api.TaskAnswer{Ask: got.Ask.ID, Option: factory.ReviewAccept}, 200, &answered)
	if answered.State != factory.TaskDone || answered.DoneAt == "" || answered.Ask != nil {
		t.Fatalf("accepted, the task is %s (done at %q)", answered.State, answered.DoneAt)
	}
	if !threadSays(t, o, path, compare.ID, "Accepted by") || !threadSays(t, o, path, write.ID, "Compare the tools is done") {
		t.Fatal("the accept is not in the threads")
	}
}

// ASK OR SAY DONE, NOT BOTH (review of PR 3170): Afi's done sent with a
// question skipped the owner's review (the question was applied, then done
// closed it), and so did one whose question was of a kind the steward lets
// Afi decide. Both are refused with words the run can act on, the task is as
// it was, and done on its own still waits for the owner's Accept.
func TestAfisDoneWithAQuestionIsRefusedAndStillReviewed(t *testing.T) {
	o, path := taskOrg(t, "edit")
	wsID := strings.TrimPrefix(path, "/v1/workstreams/")
	var ws api.Workstream
	o.do(t, "santosh", "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.Exceptions = []factory.AskException{{Kind: "docs wording"}}
	o.do(t, "santosh", "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Compare the tools", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	run := &agentDoor{h: o.h, id: wsID, asker: "santosh", runTask: made.ID}
	for _, kind := range []string{"", `,"kind":"docs wording"`} {
		_, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+made.ID+`","state":"done","handoff":"Notion wins.","ask":{"title":"Publish it too?","options":[{"label":"Yes","recommended":true},{"label":"No"}]`+kind+`}}`))
		if err == nil || !strings.Contains(err.Error(), "not both") {
			t.Fatalf("done with a question%s: %v", kind, err)
		}
		if got := taskIn(t, o, path, made.ID); got.State != factory.TaskUpNext || got.Ask != nil {
			t.Fatalf("after the refused pair the task is %s with %+v", got.State, got.Ask)
		}
	}
	agentWork(t, run, "ws_task_update", `{"task":"`+made.ID+`","state":"done","handoff":"Notion wins."}`)
	if got := taskIn(t, o, path, made.ID); got.State != factory.TaskNeeds || got.Ask == nil || !factory.IsReviewAsk(*got.Ask) {
		t.Fatalf("done on its own is %s with %+v", got.State, got.Ask)
	}
}

// THE DESK GATES A TASK'S REVIEW AND A STEWARD'S CONTROLS ON THE SERVER'S
// WORDS (review of PR 3170): an organization's list says org_task_review and
// org_task_stewards beside org_workstream_reopen.
func TestTheServerSaysItReviewsTasksAndLetsStewardsRunThem(t *testing.T) {
	o, _ := taskOrg(t, "edit")
	var features api.Features
	o.do(t, "santosh", "GET", "/v1/features", -1, nil, 200, &features)
	for _, want := range []string{api.FeatureOrgTaskReview, api.FeatureOrgTaskStewards, api.FeatureOrgWorkstreamReopen} {
		if !slices.Contains(features.Features, want) {
			t.Fatalf("features lack %s: %v", want, features.Features)
		}
	}
}

// Someone working alone keeps Afi's done as it was, and a project may say
// either way (WorkstreamRules.AcceptsAgentWork).
func TestAfisDoneStandsForSomeoneWorkingAlone(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "List the stores", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	run := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: made.ID}
	agentWork(t, run, "ws_task_update", `{"task":"`+made.ID+`","state":"done","handoff":"Three stores."}`)
	if got := taskIn(t, o, path, made.ID); got.State != factory.TaskDone {
		t.Fatalf("alone, Afi's done is %s", got.State)
	}
}

// DONE NEEDS A REAL DELIVERABLE (design note Fix 2, walkthrough #59): a run
// whose document holds only its own suggested edits nobody kept is told to
// write the text in, and its task is not done.
func TestAfisDoneIsRefusedOnADocumentItOnlySuggestedTo(t *testing.T) {
	o := newWSOrg(t)
	ws := o.create(t, "santosh", api.WorkstreamNew{Name: "Pantry"})
	path := "/v1/workstreams/" + ws.ID
	made := o.task(t, "santosh", path, api.TaskCreate{Title: "Write the recommendation", DoneBy: factory.TaskDoneBy{Kind: factory.TaskByAfi}})
	run := &agentDoor{h: o.h, id: ws.ID, asker: "santosh", runTask: made.ID}
	file := agentWork(t, run, "ws_file_create", `{"name":"Recommendation","markdown":"Stub."}`)["file"].(map[string]any)
	id := file["id"].(string)
	base := int(file["rev"].(float64))
	agentWork(t, run, "ws_file_suggest", `{"file":"`+id+`","base_version":`+strconv.Itoa(base)+`,"why":"The real text","edits":[{"find":"Stub.","replace":"Notion, for its sharing."}]}`)
	_, err := run.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+made.ID+`","state":"done","handoff":"Wrote it.","results":[{"file":"`+id+`"}]}`))
	if err == nil || !strings.Contains(err.Error(), "not kept") {
		t.Fatalf("done on an unwritten document: %v", err)
	}
	if got := taskIn(t, o, path, made.ID); got.State == factory.TaskDone {
		t.Fatal("the task was done on an unwritten document")
	}
}

func agentWork(t *testing.T, d *agentDoor, tool, args string) map[string]any {
	t.Helper()
	line, err := d.Work(context.Background(), tool, json.RawMessage(args))
	if err != nil {
		t.Fatalf("%s %s: %v", tool, args, err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(line), &out); err != nil {
		t.Fatalf("%s answered %q", tool, line)
	}
	return out
}

func taskIn(t *testing.T, o *wsOrg, path, id string) api.WorkstreamTask {
	t.Helper()
	for _, x := range o.tasks(t, "santosh", path) {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("no task %s", id)
	return api.WorkstreamTask{}
}

func threadSays(t *testing.T, o *wsOrg, path, id, words string) bool {
	t.Helper()
	var thread struct {
		Events []api.WorkstreamTaskEvent `json:"events"`
	}
	o.do(t, "santosh", "GET", path+"/tasks/"+id+"/events", -1, nil, 200, &thread)
	for _, e := range thread.Events {
		if strings.Contains(e.Text, words) {
			return true
		}
	}
	return false
}

// afiAcceptsItsOwnWork lets Afi's done stand in the project at path
// (WorkstreamRules.AcceptsAgentWork), written by who, its steward: for a test
// of a project with more than one person whose subject is not the owner's
// review of Afi's work.
func afiAcceptsItsOwnWork(t *testing.T, o *wsOrg, who, path string) {
	t.Helper()
	var ws api.Workstream
	o.do(t, who, "GET", path, -1, nil, 200, &ws)
	rules := ws.Rules
	rules.AcceptsAgentWork = factory.AcceptsAgentWorkAgent
	o.do(t, who, "PATCH", path, ws.Rev, api.WorkstreamPatch{Rules: &rules}, 200, nil)
}

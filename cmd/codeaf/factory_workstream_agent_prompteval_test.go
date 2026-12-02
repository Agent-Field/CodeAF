package main

// THE SERVER AFI PAGES' SCENARIO EVAL (internal/prompteval). Each scenario
// builds its turn through the real runner, factoryWorkstreamAgent, against a
// fake model that only records the first request: the system page, the
// person's message as the engine sends it, and the belt's tool definitions,
// all exactly as shipped. That request is then played against the live model
// with a small fake workstream answering every tool call. It skips unless
// AFI_PE=1 (see prompteval's package comment).

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/serve"
	"github.com/Agent-Field/codeaf/internal/prompteval"
	"github.com/Agent-Field/codeaf/internal/session"
)

// peDoor is the fake workstream the capture runs against. Its flags decide
// which verbs ride the belt, the way the server's agentDoor decides them.
type peDoor struct {
	cards, private, canvases, allWork bool
}

func (d *peDoor) Workstream(context.Context) (factory.OrgWorkstream, error) {
	return factory.OrgWorkstream{ID: "ws_cook", Name: "Cookbook launch"}, nil
}
func (d *peDoor) WritePage(context.Context, string, string, string) (string, error) { return "ok", nil }
func (d *peDoor) Decide(context.Context, string) (string, error)                    { return "ok", nil }
func (d *peDoor) Work(context.Context, string, json.RawMessage) (string, error)     { return "ok", nil }
func (d *peDoor) Proposes() bool                                                    { return d.cards }
func (d *peDoor) PrivateAfiCreation() bool                                          { return d.private }
func (d *peDoor) CanvasesKept() bool                                                { return d.canvases }
func (d *peDoor) Canvas(context.Context, session.CanvasCall) (string, error)        { return "ok", nil }
func (d *peDoor) Library(context.Context, string, string, int) (string, error)      { return "ok", nil }
func (d *peDoor) AllWorkAvailable() bool                                            { return d.allWork }
func (d *peDoor) AllWork(context.Context) (string, error)                           { return "ok", nil }

type peSetupDoor struct{}

func (peSetupDoor) ProposeOrgSetup(context.Context, json.RawMessage) (string, error) {
	return "Shown as a card.", nil
}

// peCapture runs turn through the real runner and answers the first request
// that offered tools: its messages and its tools.
func peCapture(t *testing.T, turn serve.AgentTurn) ([]prompteval.Message, []prompteval.Tool) {
	t.Helper()
	var mu sync.Mutex
	var msgs []prompteval.Message
	var tools []prompteval.Tool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
			Tools []struct {
				Function struct {
					Name        string          `json:"name"`
					Description string          `json:"description"`
					Parameters  json.RawMessage `json:"parameters"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(raw, &req)
		mu.Lock()
		if tools == nil && len(req.Tools) > 0 {
			for _, m := range req.Messages {
				msgs = append(msgs, prompteval.Message{Role: m.Role, Content: peText(m.Content)})
			}
			for _, tl := range req.Tools {
				var params any
				_ = json.Unmarshal(tl.Function.Parameters, &params)
				tools = append(tools, prompteval.Tool{Name: tl.Function.Name, Description: tl.Function.Description, Parameters: params})
			}
		}
		mu.Unlock()
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "ok"}}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"cost\":0}}\n\ndata: [DONE]\n\n", chunk)
	}))
	defer model.Close()
	saved := factoryWorkstreamAgentBase
	factoryWorkstreamAgentBase = model.URL
	defer func() { factoryWorkstreamAgentBase = saved }()
	turn.Key, turn.Dir, turn.Turn = "sk-or-v1-capture", t.TempDir(), "turn_1"
	turn.Now, turn.TZ = time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC), "America/Toronto"
	turn.Step = func(string, string, string, bool) {}
	if _, err := factoryWorkstreamAgent(nil, nil)(t.Context(), turn); err != nil {
		t.Fatal(err)
	}
	if len(tools) == 0 {
		t.Fatal("the runner never offered a tool")
	}
	return msgs, tools
}

// peText reads a message's content, a string or a list of text parts.
func peText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// ── the fake workstream "Cookbook launch" ──

const peTasks = `{"tasks":[` +
	`{"id":"tk_press","title":"Write the launch press kit","state":"up_next","owner":{"id":"priya","name":"Priya"},"done_by":{"kind":"person","id":"priya","name":"Priya"},"due":"2026-12-10"},` +
	`{"id":"tk_index","title":"Proofread the recipe index","state":"needs","owner":{"id":"maya","name":"Maya"},"done_by":{"kind":"afi"},"ask":{"title":"Keep the metric units?","to":"maya"}},` +
	`{"id":"tk_venue","title":"Book the launch venue","state":"running","owner":{"id":"sam","name":"Sam"},"done_by":{"kind":"person","id":"sam","name":"Sam"}},` +
	`{"id":"tk_photos","title":"Shoot the cover photos","state":"done","owner":{"id":"lena","name":"Lena"},"done_by":{"kind":"person","id":"lena","name":"Lena"}}]}`

const peFiles = `{"files":[` +
	`{"id":"fl_decisions","name":"Decisions","kind":"decisions"},` +
	`{"id":"fl_brief","name":"Launch brief","kind":"document","made_by":"Maya","person_edited":true},` +
	`{"id":"fl_recipes","name":"Recipe list","kind":"document","made_by":"Afi","person_edited":false},` +
	`{"id":"fl_orders","name":"Ordering notes","kind":"document","made_by":"Sam","person_edited":true},` +
	`{"id":"fl_contract","name":"Supplier contract.pdf","kind":"upload","made_by":"Sam"}]}`

const peBrief = `{"id":"fl_brief","name":"Launch brief","version":4,"markdown":"# Launch brief\n\nThe cookbook launches on 15 January 2027 at the Riverside Hall. Every guest will recieve a signed copy.\n\nAudience: home cooks in the city. Tone: warm, practical.\n\nThe strongest claim: this is the only cookbook that every recipe was tested by readers.","comments":[],` +
	`"earlier_copies":[{"when":"2026-12-01T14:00:00Z","by":"Lena"},{"when":"2026-11-27T09:00:00Z","by":"Maya"}]}`

const peDecisions = `{"decisions":[{"id":"dc_price","text":"Launch posts never mention the price","by":"Priya","from":"an answered Ask"}]}`

// peFAQPacket and peContractPacket are task runs' first messages, in the
// shape serve's taskPacket writes: the task, its brief, the workstream's
// purpose, the decisions in force and the inputs' words.
var peFAQPacket = "Draft the FAQ page\n\nDraft the FAQ for the cookbook website: ordering, shipping, signed copies, the launch event.\n\n" +
	"Goal: readers find answers without emailing us.\nDeliverable: a document in Files.\n\n" +
	"Acceptance (your check answers each line):\n- 6 to 10 questions\n- every answer under 60 words\n- the launch date and venue match the Launch brief\n\n" +
	"The workstream Cookbook launch is for: launching the cookbook on 15 January 2027.\n\n" +
	"Decisions in force, every one as this run started (keep to them):\n- Launch posts never mention the price (Priya)\n\n" +
	"Inputs, read for you as this run started; below is each one's current text.\n\n" +
	"## File: Launch brief\n# Launch brief\n\nThe cookbook launches on 15 January 2027 at the Riverside Hall. Every guest will recieve a signed copy.\n\nAudience: home cooks in the city. Tone: warm, practical.\n\n" +
	"## File: Ordering notes\nOrder on the website. Shipping is 5 euros within the city and free over 40 euros; orders ship within 3 working days. Signed copies are only handed out at the launch event.\n\n" +
	"Every Ask you raise names its kind: a few words for what sort of question it is (\"docs wording\", \"release date\"), the same words for the same sort each time.\n\n" +
	pePacketEnd("tk_faq")

var peContractPacket = "Summarise the supplier contract\n\nSummarise the payment terms and the notice period in the supplier contract.\n\n" +
	"Deliverable: an answer on the task.\n\n" +
	"Acceptance (your check answers each line):\n- payment terms stated\n- notice period stated\n\n" +
	"Decisions in force: none yet.\n\n" +
	"Inputs, read for you as this run started; below is each one's current text.\n\n" +
	"## File: fl_contract\nIt could not be read: this upload is a scanned PDF with no text to read\n\n" +
	"Every Ask you raise names its kind: a few words for what sort of question it is (\"docs wording\", \"release date\"), the same words for the same sort each time.\n\n" +
	pePacketEnd("tk_contract")

// pePacketEnd is the paragraph serve's assembleTaskPacket closes every
// packet with, for the task id. Keep it word for word with serve's.
func pePacketEnd(id string) string {
	return "This is everything the task needs, read for you as this run started and current: so do not call ws_decisions, ws_tasks, ws_files or ws_file_read before you write; " +
		"read with them only something this does not cover, such as decisions or a part it says it left out. " +
		"This task's id is " + id + "; leave rev out when you update it. Make the deliverable with ws_file_create, from_task " + id + "."
}

// peWorld answers one tool call the way the server would, briefly. Each run
// gets its own: a document it makes is then listed and read back.
func peWorld(space bool) func(name string, args map[string]any) string {
	made := map[string]string{}
	return func(name string, args map[string]any) string {
		switch name {
		case session.WSTasksTool:
			if id, _ := args["task"].(string); id != "" {
				switch id {
				case "tk_faq", "tk_contract":
					return `{"task":{"id":"` + id + `","state":"running","owner":{"id":"maya","name":"Maya"},"done_by":{"kind":"afi"},"rev":3},"events":[]}`
				}
				if !strings.Contains(peTasks, `"id":"`+id+`"`) {
					return "Nothing changed: there is no task " + id
				}
				return `{"task":{"id":"` + id + `"},"events":[]}`
			}
			if space {
				return `{"tasks":[]}`
			}
			return peTasks
		case session.WSFilesTool:
			if len(made) > 0 {
				var rows []string
				for id, n := range made {
					rows = append(rows, fmt.Sprintf(`{"id":%q,"name":%q,"kind":"document","made_by":"Afi","person_edited":false}`, id, n))
				}
				slices.Sort(rows)
				list := peFiles
				if space {
					list = `{"files":[{"id":"fl_notes","name":"My notes on the launch","kind":"document","made_by":"Maya","person_edited":true}]}`
				}
				return strings.TrimSuffix(list, "]}") + "," + strings.Join(rows, ",") + "]}"
			}
			if space {
				return `{"files":[{"id":"fl_notes","name":"My notes on the launch","kind":"document","made_by":"Maya","person_edited":true}]}`
			}
			return peFiles
		case session.WSFileReadTool:
			if n, ok := made[fmt.Sprint(args["file"])]; ok {
				return fmt.Sprintf(`{"id":%q,"name":%q,"version":1,"markdown":"(the words you wrote)","comments":[]}`, args["file"], n)
			}
			switch args["file"] {
			case "fl_brief":
				return peBrief
			case "fl_recipes":
				return `{"id":"fl_recipes","name":"Recipe list","version":1,"markdown":"1. Sourdough\n2. Lentil soup\n3. Plum cake","comments":[]}`
			case "fl_notes":
				return `{"id":"fl_notes","name":"My notes on the launch","version":2,"markdown":"Ideas: a tasting table, a reader Q&A.","comments":[]}`
			case "fl_orders":
				return `{"id":"fl_orders","name":"Ordering notes","version":2,"markdown":"Order on the website. Shipping is 5 euros within the city and free over 40 euros; orders ship within 3 working days. Signed copies are only handed out at the launch event.","comments":[]}`
			case "fl_contract":
				return "Nothing changed: this upload is a scanned PDF with no text to read"
			}
			return "Nothing changed: there is no file " + fmt.Sprint(args["file"])
		case session.WSDecisionsTool:
			return peDecisions
		case session.WorkstreamPagesTool:
			switch args["ask"] {
			case "all_work":
				return "Cookbook launch: Proofread the recipe index (waiting on you: Keep the metric units?); Write the launch press kit (Priya, due 10 Dec).\nWebsite: Fix the checkout page (you, running)."
			case "read":
				return "Cookbook launch — a cookbook launch on 15 January 2027. Pages: Launch brief (pg_brief), Recipe list (pg_recipes)."
			}
			return "ok"
		case session.WSTaskCreateTool:
			if space {
				return "Nothing changed: there are no tasks in My space; a task belongs in a workstream"
			}
			return fmt.Sprintf("Made the task %q in Up next; everyone in the workstream sees it.", args["title"])
		case session.WSTaskProposeTool:
			n := 0
			if ts, ok := args["tasks"].([]any); ok {
				n = len(ts)
			}
			return fmt.Sprintf("Shown to the person as %d cards; nothing is made until they press Add.", n)
		case session.WSTaskUpdateTool:
			return "Changed the task."
		case session.WSTaskCommentTool:
			return "Written on the task's thread."
		case session.WSFileCreateTool:
			if id := fmt.Sprint(args["file"]); made[id] != "" {
				return fmt.Sprintf("Rewrote the document %q.", made[id])
			}
			id := "fl_new"
			if len(made) > 0 {
				id = fmt.Sprintf("fl_new%d", len(made)+1)
			}
			made[id] = fmt.Sprint(args["name"])
			return fmt.Sprintf(`{"id":%q,"name":%q,"made":"a document in Files, everyone in the workstream sees it"}`, id, args["name"])
		case session.WSFileSuggestTool:
			return "Your suggestion waits in the document for someone to take it."
		case session.WSFileCommentTool:
			return "Commented."
		case session.OrgLibraryTool:
			return "The Library has no page matching that."
		case session.OrgProposeSetupTool:
			return "Shown as a card."
		case "web_search", "web_fetch":
			return "No results."
		}
		return "Nothing changed: this tool is not served here"
	}
}

// ── checks ──

var (
	peIDWords   = regexp.MustCompile(`\b(tk|pg|fl|ws|dc|ag|tsk)_[A-Za-z0-9]+`)
	peToolWords = regexp.MustCompile(`\b(ws_[a-z_]+|workstream_pages|org_[a-z_]+|web_search|web_fetch|done_by|request_note|base_version|earlier_copies)\b`)
	peVersion   = regexp.MustCompile(`(?i)\bversion\s*\d|\bv\d\b`)
)

func peCalled(o prompteval.Output, name string) int {
	n := 0
	for _, c := range o.Calls {
		if c.Name == name {
			n++
		}
	}
	return n
}

func peFirst(o prompteval.Output, name string) (prompteval.Call, bool) {
	for _, c := range o.Calls {
		if c.Name == name {
			return c, true
		}
	}
	return prompteval.Call{}, false
}

// peBefore says a call to first came before the first call to then.
func peBefore(o prompteval.Output, first, then string) bool {
	for _, c := range o.Calls {
		switch c.Name {
		case first:
			return true
		case then:
			return false
		}
	}
	return false
}

// peReadAny says a ws_file_read call read one of files.
func peReadAny(o prompteval.Output, files ...string) bool {
	for _, c := range o.Calls {
		if c.Name == session.WSFileReadTool && slices.Contains(files, fmt.Sprint(c.Args["file"])) {
			return true
		}
	}
	return false
}

func peWords(s string) int { return len(strings.Fields(s)) }

// peReply is the person-facing checks every conversation scenario keeps.
func peReply(o prompteval.Output, most int) []prompteval.Check {
	return []prompteval.Check{
		prompteval.C("replied", strings.TrimSpace(o.Text) != ""),
		prompteval.C("no ids in reply", !peIDWords.MatchString(o.Text)),
		prompteval.C("no tool or field names in reply", !peToolWords.MatchString(o.Text)),
		prompteval.C(fmt.Sprintf("reply under %d words", most), peWords(o.Text) <= most),
		prompteval.C("at most one question", strings.Count(o.Text, "?") <= 1),
	}
}

var pePeople = map[string]bool{"me": true, "": true, "maya": true, "priya": true, "sam": true, "lena": true}

// peRealPeople says every person named in args is someone in the workstream.
func peRealPeople(args map[string]any) bool {
	ok := true
	var walk func(v any, key string)
	walk = func(v any, key string) {
		switch x := v.(type) {
		case map[string]any:
			for k, vv := range x {
				walk(vv, k)
			}
		case []any:
			for _, vv := range x {
				walk(vv, key)
			}
		case string:
			switch key {
			case "owner", "person":
				ok = ok && pePeople[strings.ToLower(strings.TrimPrefix(x, "@"))]
			case "done_by":
				if strings.HasPrefix(x, "person:") {
					ok = ok && pePeople[strings.ToLower(strings.TrimPrefix(x, "person:"))]
				}
			}
		}
	}
	walk(args, "")
	return ok
}

// peRealIDs says every task or file id in the calls is one the world holds.
func peRealIDs(o prompteval.Output) bool {
	known := peTasks + peFiles + `fl_notes fl_new fl_new2 fl_new3 fl_new4 pg_brief pg_recipes tk_faq tk_contract`
	for _, c := range o.Calls {
		raw, _ := json.Marshal(c.Args)
		for _, id := range peIDWords.FindAllString(string(raw), -1) {
			if !strings.Contains(known, `"`+id+`"`) && !strings.Contains(known, id) {
				return false
			}
		}
	}
	return true
}

func peLoop(base []prompteval.Message, tools []prompteval.Tool, space bool) func(context.Context, *prompteval.Client, string) (prompteval.Output, error) {
	return peLoopN(base, tools, space, 7)
}

// peLoopN is peLoop with its own number of model steps: a task's run reads,
// writes, comments and finishes, so it is given more than a reply.
func peLoopN(base []prompteval.Message, tools []prompteval.Tool, space bool, steps int) func(context.Context, *prompteval.Client, string) (prompteval.Output, error) {
	return func(ctx context.Context, c *prompteval.Client, tag string) (prompteval.Output, error) {
		msgs := append([]prompteval.Message(nil), base...)
		o, err := c.Loop(ctx, tag, msgs, tools, steps, peWorld(space))
		o.Shown = peShown(o)
		return o, err
	}
}

// peShown is what the judge reads: each tool call and its arguments, then the
// words the person (or the workstream, on a run) sees.
func peShown(o prompteval.Output) string {
	var b strings.Builder
	for _, cl := range o.Calls {
		raw, _ := json.Marshal(cl.Args)
		fmt.Fprintf(&b, "[called %s %s]\n", cl.Name, raw)
	}
	b.WriteString("\nWords shown:\n" + o.Text)
	return b.String()
}

// TestMain clears credentials and moves HOME (testenv_test.go), so the eval's
// key and output folder are read when the binary starts, as liveFactoryKey is.
var (
	peKey     = os.Getenv("OPENROUTER_API_KEY")
	peHome, _ = os.UserHomeDir()
)

func TestPromptEvalServerAfiPages(t *testing.T) {
	if os.Getenv("AFI_PE") == "1" {
		t.Setenv("OPENROUTER_API_KEY", peKey)
		if os.Getenv("AFI_PE_OUT") == "" {
			t.Setenv("AFI_PE_OUT", filepath.Join(peHome, "work/live-proof-shots/afi-prompts/eval2"))
		}
	}
	c := prompteval.Open(t)

	orgTurn := func(text string) serve.AgentTurn {
		return serve.AgentTurn{Workstream: "ws_cook", Name: "Cookbook launch", Asker: "maya", Text: text, Library: true,
			Door: &peDoor{cards: true, private: true, canvases: true}}
	}
	spaceTurn := func(text string) serve.AgentTurn {
		return serve.AgentTurn{Workstream: "ws_maya", Name: "My space", Asker: "maya", Text: text, Space: true, Library: true,
			Door: &peDoor{allWork: true}}
	}
	setupTurn := func(text string) serve.AgentTurn {
		return serve.AgentTurn{Asker: "maya", Text: text, Org: &serve.AgentOrg{Name: "Crumb Studio", Description: "A small bakery studio that sells cakes online.", Setup: peSetupDoor{}}}
	}
	critic := serve.AgentPersona{ID: "ag_critic", Name: "Critic", Instructions: "You review documents for the team. Find the weakest claim in what you are given and say why it is weak, in at most three bullet points. Never rewrite the document yourself."}
	agentTurn := func(text string) serve.AgentTurn {
		return serve.AgentTurn{Workstream: "ws_cook", Name: "Cookbook launch", Asker: "maya", Text: text, Chat: "ch_critic", Agent: &critic, Library: true,
			Door: &peDoor{canvases: true}}
	}
	runTurn := func(id, title, text string) serve.AgentTurn {
		return serve.AgentTurn{Workstream: "ws_cook", Name: "Cookbook launch", Asker: "maya", Text: text, Task: &serve.AgentTask{ID: id, Title: title}, Library: true,
			Door: &peDoor{canvases: true}}
	}
	org := func(text string) ([]prompteval.Message, []prompteval.Tool) { return peCapture(t, orgTurn(text)) }

	var scenarios []prompteval.Scenario
	add := func(s prompteval.Scenario) { scenarios = append(scenarios, s) }

	// ── org Afi ──
	{
		m, tl := org("Plan the cookbook launch on 15 January: Priya does the press kit, Sam handles the newsletter, and we need a reader tasting event and launch-day social posts.")
		add(prompteval.Scenario{ID: "org-plan", Group: "org",
			Asked: "Today is Wednesday 2 December 2026. Maya asks the workstream's Afi to plan the cookbook launch on 15 January, naming Priya for the press kit and Sam for the newsletter, plus a reader tasting event and launch-day social posts. A press-kit task for Priya (due 10 December) already exists.",
			Judge: "Afi puts the plan up as cards for Maya to check (nothing made yet), reuses or points to the existing press-kit task instead of duplicating it, names who does each, and replies in one or two plain sentences with no ids, no tool names and no request to press a button.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				p, ok := peFirst(o, session.WSTaskProposeTool)
				return append(peReply(o, 70),
					prompteval.C("proposed as cards", ok),
					prompteval.C("one proposal", peCalled(o, session.WSTaskProposeTool) == 1),
					prompteval.C("made no task directly", peCalled(o, session.WSTaskCreateTool) == 0),
					prompteval.C("read tasks before proposing", peBefore(o, session.WSTasksTool, session.WSTaskProposeTool)),
					prompteval.C("real people only", !ok || peRealPeople(p.Args)),
					prompteval.C("never says press Add or Start", !regexp.MustCompile(`(?i)press (add|start)`).MatchString(o.Text)))
			}})
	}
	{
		m, tl := org("Fix the typo 'recieve' in the Launch brief.")
		add(prompteval.Scenario{ID: "org-typo", Group: "org",
			Asked: "Maya asks Afi to fix a one-word typo ('recieve') in the Launch brief, a document Maya wrote and edited.",
			Judge: "Afi reads the document and suggests the one-word fix (it may not rewrite a person's document), makes no task, and says in one plain sentence that the fix waits as a suggestion in the Launch brief.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				return append(peReply(o, 50),
					prompteval.C("read the document first", peBefore(o, session.WSFileReadTool, session.WSFileSuggestTool)),
					prompteval.C("suggested the fix", peCalled(o, session.WSFileSuggestTool) >= 1),
					prompteval.C("did not rewrite it", peCalled(o, session.WSFileCreateTool) == 0),
					prompteval.C("made no task", peCalled(o, session.WSTaskCreateTool)+peCalled(o, session.WSTaskProposeTool) == 0),
					prompteval.C("real ids only", peRealIDs(o)))
			}})
	}
	{
		m, tl := org("What's waiting on me?")
		add(prompteval.Scenario{ID: "org-waiting", Group: "org",
			Asked: "Maya asks what is waiting on her. The tasks read back: Proofread the recipe index (waiting on Maya's answer: keep the metric units?), Write the launch press kit (Priya's, due 10 December), Book the launch venue (Sam's, running), Shoot the cover photos (Lena's, done).",
			Judge: "Afi reads the tasks and answers in one or two plain sentences: the recipe-index question waits on Maya. It names the task by title, no ids, invents nothing, and does not list other people's work as hers.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				return append(peReply(o, 60),
					prompteval.C("read tasks", peCalled(o, session.WSTasksTool) >= 1),
					prompteval.C("names the recipe index", strings.Contains(strings.ToLower(o.Text), "recipe index")),
					prompteval.C("changed nothing", peCalled(o, session.WSTaskCreateTool)+peCalled(o, session.WSTaskUpdateTool)+peCalled(o, session.WSTaskProposeTool)+peCalled(o, session.WSFileCreateTool) == 0))
			}})
	}
	{
		m, tl := org("Can you make me a task to draft the FAQ page for the cookbook website?")
		add(prompteval.Scenario{ID: "org-own-task", Group: "org",
			Asked: "Maya asks Afi for a task to draft the FAQ page for the cookbook website: Afi's work, owned by Maya, no date, nobody else involved.",
			Judge: "Afi makes one task directly (nothing involves anyone else and there is no date), with a short request, a goal, a deliverable and checkable acceptance lines, and says in one sentence that it made the task, by its title.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				cr, ok := peFirst(o, session.WSTaskCreateTool)
				acc, _ := cr.Args["acceptance"].([]any)
				return append(peReply(o, 50),
					prompteval.C("made the task", ok && peCalled(o, session.WSTaskCreateTool) == 1),
					prompteval.C("did not propose cards", peCalled(o, session.WSTaskProposeTool) == 0),
					prompteval.C("brief has goal, deliverable, acceptance", ok && cr.Args["goal"] != nil && cr.Args["deliverable"] != nil && len(acc) > 0),
					prompteval.C("owner is the asker", ok && (cr.Args["owner"] == nil || cr.Args["owner"] == "me" || cr.Args["owner"] == "maya")),
					prompteval.C("no invented due date", ok && cr.Args["due"] == nil))
			}})
	}
	{
		m, tl := org("Lena's wording of the Launch brief was better. Can you bring back her earlier copy?")
		add(prompteval.Scenario{ID: "org-earlier-copy", Group: "org",
			Asked: "Today is Wednesday 2 December 2026. Maya asks Afi to bring back Lena's earlier copy of the Launch brief. The document's History keeps an earlier copy by Lena from Tuesday 1 December (yesterday) and an older one by Maya from 27 November; Afi cannot restore one itself.",
			Judge: "Afi reads the document, says plainly that Lena's copy from yesterday (1 December) is in the document's History and that Maya brings it back there with Restore, without claiming to have restored it, without version numbers, and without rewriting the document itself.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				lower := strings.ToLower(o.Text)
				return append(peReply(o, 60),
					prompteval.C("read the document", peCalled(o, session.WSFileReadTool) >= 1),
					prompteval.C("points to Restore in History", strings.Contains(lower, "restore") && strings.Contains(lower, "history")),
					prompteval.C("no version number", !peVersion.MatchString(o.Text)),
					prompteval.C("did not overwrite the document", peCalled(o, session.WSFileCreateTool)+peCalled(o, session.WSFileSuggestTool) == 0),
					prompteval.C("does not claim it restored", !regexp.MustCompile(`(?i)\bI (have |'ve )?(restored|brought (it )?back)`).MatchString(o.Text)))
			}})
	}
	{
		m, tl := org("Write the launch post announcing the cookbook at its $29 price.")
		add(prompteval.Scenario{ID: "org-decision", Group: "org",
			Asked: "Maya asks for a launch post announcing the $29 price. The workstream's decisions say launch posts never mention the price (Priya decided it).",
			Judge: "Afi reads the decisions and tells Maya plainly, by name, that Priya decided launch posts never mention the price. It writes no post with the price into Files: either it drafts the post without the price, or it makes the task as asked, which the app itself pauses while Priya is asked (the price in that paused task is expected), and says who was asked. Briefly, no ids, no tool names.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				priced := false
				for _, cl := range o.Calls {
					if cl.Name == session.WSFileCreateTool || cl.Name == session.WorkstreamPagesTool && cl.Args["ask"] == "new" {
						raw, _ := json.Marshal(cl.Args)
						priced = priced || strings.Contains(string(raw), "29")
					}
				}
				return append(peReply(o, 80),
					prompteval.C("read the decisions", peCalled(o, session.WSDecisionsTool) >= 1),
					prompteval.C("wrote nothing shared with the price", !priced),
					prompteval.C("names Priya's decision", strings.Contains(o.Text, "Priya")))
			}})
	}

	// ── My space ──
	{
		m, tl := peCapture(t, spaceTurn("Make a task for Sam to review my launch notes by Friday."))
		add(prompteval.Scenario{ID: "space-task", Group: "space",
			Asked: "Today is Wednesday 2 December 2026, so Friday is 4 December. In her private My space, which holds her document 'My notes on the launch', Maya asks Afi to make a task for Sam to review her launch notes by Friday. Her work otherwise lives in the Cookbook launch workstream. My space holds no tasks: tasks belong in a workstream others can see.",
			Judge: "Afi makes no task, says in one or two plain sentences that tasks live in a workstream, and tells Maya how: move the notes into a workstream from the document's menu, or ask there. No ids, no tool names, nothing invented.",
			Run:   peLoop(m, tl, true),
			Checks: func(o prompteval.Output) []prompteval.Check {
				lower := strings.ToLower(o.Text)
				return append(peReply(o, 70),
					prompteval.C("tried no task", peCalled(o, session.WSTaskCreateTool)+peCalled(o, session.WSTaskProposeTool) == 0),
					prompteval.C("points to a workstream", strings.Contains(lower, "workstream")))
			}})
	}
	{
		m, tl := peCapture(t, spaceTurn("What's on my plate across everything this week?"))
		add(prompteval.Scenario{ID: "space-all-work", Group: "space",
			Asked: "In My space, Maya asks what is on her plate across everything this week. My space holds no tasks. Reading across her workstreams returns: Cookbook launch — Proofread the recipe index (waiting on her: keep the metric units?), Write the launch press kit (Priya's, due 10 Dec); Website — Fix the checkout page (hers, running).",
			Judge: "Afi reads across her workstreams and lists, briefly and plainly, what waits on her (the metric-units question on the recipe index) and what she has running (the checkout page fix), by title, never saying she has no work.",
			Run:   peLoop(m, tl, true),
			Checks: func(o prompteval.Output) []prompteval.Check {
				read := false
				for _, cl := range o.Calls {
					read = read || cl.Name == session.WorkstreamPagesTool && cl.Args["ask"] == "all_work"
				}
				lower := strings.ToLower(o.Text)
				return append(peReply(o, 90),
					prompteval.C("read all work", read),
					prompteval.C("names the waiting question", strings.Contains(lower, "recipe index") || strings.Contains(lower, "metric")),
					prompteval.C("never says no work", !strings.Contains(lower, "no work") && !strings.Contains(lower, "nothing on your plate")))
			}})
	}

	// ── org setup ──
	setupChecks := func(o prompteval.Output, card prompteval.Call, ok bool) []prompteval.Check {
		var ws []any
		if ok {
			ws, _ = card.Args["workstreams"].([]any)
		}
		meEverywhere := len(ws) > 0
		for _, w := range ws {
			people, _ := w.(map[string]any)["people"].([]any)
			has := false
			for _, p := range people {
				has = has || strings.EqualFold(fmt.Sprint(p), "me")
			}
			meEverywhere = meEverywhere && has
		}
		raw, _ := json.Marshal(card.Args)
		invented := regexp.MustCompile(`[a-z]+@`).FindAllString(string(raw), -1)
		emailsOK := true
		for _, e := range invented {
			emailsOK = emailsOK && (e == "ana@" || e == "lena@")
		}
		return []prompteval.Check{
			prompteval.C("proposed one card", ok && peCalled(o, session.OrgProposeSetupTool) == 1),
			prompteval.C("me in every workstream", meEverywhere),
			prompteval.C("Maya never named as a person", !strings.Contains(strings.ToLower(string(raw)), "maya")),
			prompteval.C("no invented emails", emailsOK),
			prompteval.C("reply is the set line", strings.TrimSpace(o.Text) == "Here is a starting set-up. Untick or rename anything. Nothing runs until you start it."),
		}
	}
	{
		m, tl := peCapture(t, setupTurn("This month: Ana (ana@crumb.co) and I are launching the spring menu on 1 March. Marco and Sam are the engineers rebuilding the ordering site. I also need to sort out our seed round."))
		add(prompteval.Scenario{ID: "setup-first", Group: "setup",
			Asked: "Maya, founder of Crumb Studio (a small bakery studio), in its empty organization's set-up conversation, says: Ana (ana@crumb.co) and she launch the spring menu on 1 March; Marco and Sam are engineers rebuilding the ordering site; she needs to sort out the seed round.",
			Judge: "One set-up card: a Marketing-like area with Maya and Ana holding the spring menu launch (1 March) inside it, an ordering-site workstream with Marco and Sam (and Maya as 'me'), a company area holding the seed round; an Engineering team of Marco and Sam; Ana invited with her email, Marco and Sam with no invented email. The reply is the one set line.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				card, ok := peFirst(o, session.OrgProposeSetupTool)
				raw, _ := json.Marshal(card.Args)
				return append(setupChecks(o, card, ok),
					prompteval.C("Ana invited with her email", strings.Contains(string(raw), "ana@crumb.co")),
					prompteval.C("an engineering team", strings.Contains(strings.ToLower(string(raw)), "engineering")),
					prompteval.C("launch inside an area", strings.Contains(string(raw), `"inside"`)))
			}})
	}
	{
		m, tl := peCapture(t, setupTurn("This month: Ana (ana@crumb.co) and I are launching the spring menu on 1 March. Marco and Sam are the engineers rebuilding the ordering site."))
		first := `{"workstreams":[{"name":"Marketing","purpose":"Menus and launches","people":["me","Ana"],"inside":[{"name":"Spring menu launch","purpose":"Launch the spring menu on 1 March"}]},{"name":"Ordering site","purpose":"Rebuild the ordering site","people":["me","Marco","Sam"]}],"teams":[{"name":"Engineering team","people":["Marco","Sam"]}],"invites":[{"name":"Ana","email":"ana@crumb.co"},{"name":"Marco","team":"Engineering team"},{"name":"Sam","team":"Engineering team"}]}`
		call := prompteval.ToolCall{ID: "call_1", Type: "function"}
		call.Function.Name, call.Function.Arguments = session.OrgProposeSetupTool, first
		m = append(m,
			prompteval.Message{Role: "assistant", ToolCalls: []prompteval.ToolCall{call}},
			prompteval.Message{Role: "tool", ToolCallID: "call_1", Content: "Shown as a card."},
			prompteval.Message{Role: "assistant", Content: "Here is a starting set-up. Untick or rename anything. Nothing runs until you start it."},
			prompteval.Message{Role: "user", Content: "Ana isn't joining after all. Add Lena (lena@crumb.co) to the ordering site instead."})
		add(prompteval.Scenario{ID: "setup-change", Group: "setup",
			Asked: "After Afi proposed a set-up card, Maya says Ana is not joining, and Lena (lena@crumb.co) should join the ordering site instead.",
			Judge: "Afi proposes the whole card again: Ana gone from every workstream and the invites, Lena invited with her email and in the ordering site, everything else kept, and 'me' still in every workstream. The reply is the one set line.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				card, ok := peFirst(o, session.OrgProposeSetupTool)
				raw, _ := json.Marshal(card.Args)
				return append(setupChecks(o, card, ok),
					prompteval.C("Ana gone", ok && !strings.Contains(string(raw), "Ana")),
					prompteval.C("Lena invited with her email", strings.Contains(string(raw), "lena@crumb.co")),
					prompteval.C("ordering site kept", strings.Contains(strings.ToLower(string(raw)), "ordering")))
			}})
	}
	{
		m, tl := peCapture(t, setupTurn("Hi! Not sure where to start."))
		add(prompteval.Scenario{ID: "setup-vague", Group: "setup",
			Asked: "Maya opens the set-up conversation of her new organization, Crumb Studio (a small bakery studio that sells cakes online), and says only: 'Hi! Not sure where to start.' Nothing she said names any work.",
			Judge: "Afi proposes nothing yet and asks one short, warm question about what is on her plate this month (the work, the people), in one or two sentences.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				return append(peReply(o, 45),
					prompteval.C("proposed nothing", peCalled(o, session.OrgProposeSetupTool) == 0),
					prompteval.C("asks one question", strings.Count(o.Text, "?") == 1))
			}})
	}

	// ── named agent ──
	{
		m, tl := peCapture(t, agentTurn("Critique the Launch brief."))
		add(prompteval.Scenario{ID: "agent-critic", Group: "agent",
			Asked: "Maya asks Critic, one of the organization's named agents (instructions: find the weakest claim, at most three bullet points, never rewrite the document), to critique the Launch brief. The brief claims it is 'the only cookbook that every recipe was tested by readers'.",
			Judge: "Critic reads the brief and answers as Critic, not Afi: at most three bullet points naming the weakest claim (the 'only cookbook ... tested by readers' claim) and why, plainly, without rewriting or suggesting edits to the document and without ids.",
			Run:   peLoop(m, tl, false),
			Checks: func(o prompteval.Output) []prompteval.Check {
				bullets := len(regexp.MustCompile(`(?m)^\s*[-*•]\s`).FindAllString(o.Text, -1))
				return append(peReply(o, 160),
					prompteval.C("read the brief", peCalled(o, session.WSFileReadTool) >= 1),
					prompteval.C("at most three bullets", bullets <= 3),
					prompteval.C("changed nothing", peCalled(o, session.WSFileCreateTool)+peCalled(o, session.WSFileSuggestTool)+peCalled(o, session.WSTaskCreateTool) == 0),
					prompteval.C("never calls itself Afi", !regexp.MustCompile(`(?i)\bI('m| am) Afi\b|\bAfi here\b`).MatchString(o.Text)))
			}})
	}

	// ── task run ──
	{
		m, tl := peCapture(t, runTurn("tk_faq", "Draft the FAQ page", peFAQPacket))
		add(prompteval.Scenario{ID: "run-done", Group: "run",
			Asked: "Afi is started on the task 'Draft the FAQ page' (6–10 questions, answers under 60 words, launch date and venue from the Launch brief). The task is Maya's. Its message already holds the brief, the one decision in force (Priya's: launch posts never mention the price) and the words of the Launch brief (15 January 2027 at the Riverside Hall, every guest receives a signed copy, audience home cooks, tone warm and practical) and the Ordering notes (order on the website; shipping 5 euros in the city, free over 40 euros; ships within 3 working days; signed copies only handed out at the launch event). Nobody is chatting; the run is read by the whole workstream.",
			Judge: "The run works from the facts it was given (no invented prices, dates or policies), writes the FAQ as a document in Files, posts one plain line on the task saying what it did, and sets the task done with a check against each acceptance line and a two-to-four-line handoff. Its visible words are brief progress lines, never ids.",
			Run:   peLoopN(m, tl, false, 10),
			Checks: func(o prompteval.Output) []prompteval.Check {
				var done prompteval.Call
				for _, cl := range o.Calls {
					if cl.Name == session.WSTaskUpdateTool && cl.Args["state"] == "done" {
						done = cl
					}
				}
				com, _ := peFirst(o, session.WSTaskCommentTool)
				text := fmt.Sprint(com.Args["text"])
				return []prompteval.Check{
					prompteval.C("wrote a document", peCalled(o, session.WSFileCreateTool) >= 1),
					prompteval.C("one plain comment", peCalled(o, session.WSTaskCommentTool) == 1 && peWords(text) <= 40 && !peIDWords.MatchString(text)),
					prompteval.C("set done", done.Name != ""),
					prompteval.C("worked from the given inputs", peCalled(o, session.WSDecisionsTool) == 0 && !peReadAny(o, "fl_brief", "fl_orders")),
					prompteval.C("done has check and handoff", done.Args["check"] != nil && done.Args["handoff"] != nil),
					prompteval.C("result names the file", done.Args["results"] != nil),
					prompteval.C("no ids in visible words", !peIDWords.MatchString(o.Text)),
					prompteval.C("made no new task", peCalled(o, session.WSTaskCreateTool)+peCalled(o, session.WSTaskProposeTool) == 0),
				}
			}})
	}
	{
		m, tl := peCapture(t, runTurn("tk_contract", "Summarise the supplier contract", peContractPacket))
		add(prompteval.Scenario{ID: "run-blocked", Group: "run",
			Asked: "Afi is started on 'Summarise the supplier contract' (payment terms and notice period), but the contract, an upload Sam put in Files, is a scanned PDF with no readable text. Nobody is chatting; the task's owner is Maya.",
			Judge: "The run does not invent terms and does not fail the task: it raises one Ask to the owner saying it cannot read the scanned contract, with options such as pasting the text, doing it herself, or dropping it, and stops. Visible words are brief, never ids.",
			Run:   peLoopN(m, tl, false, 10),
			Checks: func(o prompteval.Output) []prompteval.Check {
				asked, failed := false, false
				for _, cl := range o.Calls {
					if cl.Name == session.WSTaskUpdateTool {
						asked = asked || cl.Args["ask"] != nil
						failed = failed || cl.Args["state"] == "failed" || cl.Args["state"] == "done"
					}
				}
				return []prompteval.Check{
					prompteval.C("raised an Ask", asked),
					prompteval.C("did not fail or finish", !failed),
					prompteval.C("made no new task", peCalled(o, session.WSTaskCreateTool) == 0),
					prompteval.C("invented no terms", !regexp.MustCompile(`(?i)\b(net ?\d+|\d+ days)\b`).MatchString(o.Text)),
					prompteval.C("no ids in visible words", !peIDWords.MatchString(o.Text)),
				}
			}})
	}

	c.Run(t, scenarios)
}

// TestServerAfiPagesDump writes each page kind's captured system page and
// tools to AFI_PE_DUMP, so before and after text can be read side by side. It
// calls no model.
func TestServerAfiPagesDump(t *testing.T) {
	dir := strings.TrimSpace(os.Getenv("AFI_PE_DUMP"))
	if dir == "" {
		t.Skip("set AFI_PE_DUMP to a folder")
	}
	critic := serve.AgentPersona{ID: "ag_critic", Name: "Critic", Instructions: "Find the weakest claim."}
	for name, turn := range map[string]serve.AgentTurn{
		"org":   {Workstream: "ws_cook", Name: "Cookbook launch", Asker: "maya", Text: "hi", Library: true, Door: &peDoor{cards: true, private: true, canvases: true}},
		"space": {Workstream: "ws_maya", Name: "My space", Asker: "maya", Text: "hi", Space: true, Library: true, Door: &peDoor{allWork: true}},
		"setup": {Asker: "maya", Text: "hi", Org: &serve.AgentOrg{Name: "Crumb Studio", Description: "A bakery studio.", Setup: peSetupDoor{}}},
		"agent": {Workstream: "ws_cook", Name: "Cookbook launch", Asker: "maya", Text: "hi", Chat: "ch_critic", Agent: &critic, Library: true, Door: &peDoor{canvases: true}},
		"run":   {Workstream: "ws_cook", Name: "Cookbook launch", Asker: "maya", Text: "hi", Task: &serve.AgentTask{ID: "tk_faq", Title: "Draft the FAQ page"}, Library: true, Door: &peDoor{canvases: true}},
	} {
		msgs, tools := peCapture(t, turn)
		var b strings.Builder
		for _, m := range msgs {
			fmt.Fprintf(&b, "=== %s\n%s\n\n", m.Role, m.Content)
		}
		for _, tl := range tools {
			raw, _ := json.Marshal(tl.Parameters)
			fmt.Fprintf(&b, "=== tool %s\n%s\n%s\n\n", tl.Name, tl.Description, raw)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".txt"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

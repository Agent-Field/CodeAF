package serve

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── A RUN STARTS WITH ITS CONTEXT PACKET (DESIGN §11.1–§11.2) ─────────────
//
// The work-loop audit of 2026-11-17 watched every dependant of a six-task plan
// spend four to seven tool calls (pages, ws_tasks, ws_decisions, ws_files,
// ws_tasks again) finding the release notes it was meant to build on, because
// the run was given the task's title and one paragraph and nothing else. It
// found them only because the workstream held six files.
//
//   - A TASK AN AGENT DOES IS WRITTEN AS A BRIEF. ws_task_create takes a goal,
//     a deliverable, two to six acceptance lines, inputs as references and
//     constraints; the door refuses an agent's task without the first three,
//     and every task it waits on becomes one of its inputs by itself.
//
//   - THE RUN'S FIRST MESSAGE CARRIES THE INPUTS' WORDS. taskPacket inlines
//     each input (a file's text; a task's hand-off note, check line and result
//     files; a decision's line) and the workstream's decisions in force, up to
//     [taskPacketBytes], so the doer starts writing instead of searching. Each
//     file is read through ws_file_read, the same door the model would use, so
//     a file the packet hands a run is marked as used by that task exactly as
//     one the run read itself.
//
//   - DONE CARRIES A HAND-OFF NOTE, AND THE NOTE TRAVELS. What the doer says it
//     made and assumed is kept on the task and is the first thing the next
//     task's packet says about it.

// taskPacketBytes is the most of the inputs' words one packet inlines: about
// twelve thousand tokens, the budget DESIGN §11.2 proposes.
const taskPacketBytes = 48 << 10

// taskPacketDecisionsMost is how many of the workstream's decisions in force
// the packet lists, newest kept.
const taskPacketDecisionsMost = 30

// agentBriefArgs are the brief's fields as ws_task_create takes them.
type agentBriefArgs struct {
	Goal        string                   `json:"goal"`
	Deliverable string                   `json:"deliverable"`
	Acceptance  []string                 `json:"acceptance"`
	Inputs      []factory.TaskBriefInput `json:"inputs"`
	Constraints []string                 `json:"constraints"`
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// briefOf checks the model's brief against the workstream and answers it
// clean. agentWork is whether an agent does the task: such a task is refused
// without a goal, a deliverable and its acceptance lines, because the run
// that does it never saw the conversation it came from. Every task in
// waitingOn becomes a task input when the brief does not name it already.
func (d *agentDoor) briefOf(ctx context.Context, a agentBriefArgs, waitingOn []string, agentWork bool) (*factory.TaskBrief, error) {
	b := factory.TaskBrief{Goal: a.Goal, Deliverable: a.Deliverable, Acceptance: a.Acceptance, Inputs: a.Inputs, Constraints: a.Constraints}
	for _, id := range waitingOn {
		id = strings.TrimSpace(id)
		if id != "" && !slices.ContainsFunc(b.Inputs, func(in factory.TaskBriefInput) bool { return in.Kind == factory.TaskInputTask && in.ID == id }) {
			b.Inputs = append(b.Inputs, factory.TaskBriefInput{Kind: factory.TaskInputTask, ID: id, Why: "waited on"})
		}
	}
	clean, err := factory.CleanBrief(&b)
	if err != nil {
		return nil, fmt.Errorf("invalid arguments: %v", err)
	}
	if agentWork {
		var missing []string
		if clean == nil || clean.Goal == "" {
			missing = append(missing, "goal")
		}
		if clean == nil || clean.Deliverable == "" {
			missing = append(missing, "deliverable")
		}
		if clean == nil || len(clean.Acceptance) < factory.TaskAcceptanceFewest {
			missing = append(missing, fmt.Sprintf("acceptance (%d to %d checkable lines)", factory.TaskAcceptanceFewest, factory.TaskAcceptanceMost))
		}
		if len(missing) > 0 {
			return nil, fmt.Errorf("invalid arguments: an agent's task is written so another agent who never saw this conversation can do it; it still needs %s", strings.Join(missing, ", "))
		}
	}
	if clean == nil {
		return nil, nil
	}
	return clean, d.checkInputs(ctx, clean.Inputs)
}

// checkInputs refuses an input that names nothing in this workstream, so a
// brief never points its run at a file or task that is not there.
func (d *agentDoor) checkInputs(ctx context.Context, inputs []factory.TaskBriefInput) error {
	var (
		files     map[string]bool
		tasks     map[string]bool
		decisions map[string]bool
	)
	for _, in := range inputs {
		switch in.Kind {
		case factory.TaskInputFile:
			if files == nil {
				all, err := d.files(ctx, "")
				if err != nil {
					return err
				}
				files = map[string]bool{}
				for _, f := range all.Files {
					files[f.ID] = true
				}
				if all.From != nil {
					for _, f := range all.From.Files {
						files[f.ID] = true
					}
				}
			}
			if !files[in.ID] {
				return fmt.Errorf("invalid arguments: this workstream has no file %q; an input names a file by its id from ws_files", in.ID)
			}
		case factory.TaskInputTask:
			if tasks == nil {
				all, err := d.tasks(ctx)
				if err != nil {
					return err
				}
				tasks = map[string]bool{}
				for _, t := range all {
					tasks[t.ID] = true
				}
			}
			if !tasks[in.ID] {
				return fmt.Errorf("invalid arguments: this workstream has no task %q; an input names a task by its id from ws_tasks", in.ID)
			}
		case factory.TaskInputDecision:
			if decisions == nil {
				ws, err := d.Workstream(ctx)
				if err != nil {
					return err
				}
				decisions = map[string]bool{}
				for _, x := range factory.CurrentDecisions(ws.Decisions) {
					decisions[x.ID] = true
				}
			}
			if !decisions[in.ID] {
				return fmt.Errorf("invalid arguments: this workstream has no decision %q in force; ws_decisions lists them", in.ID)
			}
		}
	}
	return nil
}

// packetPart is one input's words in a packet, before the budget is shared.
type packetPart struct {
	head string
	// lead is said whole (a hand-off note, a check line); body is cut to the
	// part's share of the budget.
	lead, body string
	// more says how to read on when body is cut.
	more string
}

type taskRunPacket struct {
	message        string
	projectContext string
}

func (p taskRunPacket) modelText() string { return p.message + p.projectContext }

// taskPacket is the first message of t's run: words (the task and, for work
// sent back, why) followed by its brief, the workstream's decisions in force,
// and the words of every input, inlined up to taskPacketBytes. A part that
// cannot be read is named with why, never dropped silently. It answers the
// packet and the names of what it inlined. Automatically shared project
// documents stay separate so the model reads them without saving them.
func (h *Handler) taskPacket(ctx context.Context, d *agentDoor, task, words string) (taskRunPacket, []string) {
	t, err := d.task(ctx, task)
	if err != nil {
		return taskRunPacket{message: words}, nil
	}
	ws, _ := d.Workstream(ctx)
	return h.assembleTaskPacket(ctx, d, ws, t, words, nil)
}

type retryPacketInput struct {
	id, name string
	part     packetPart
}

func (h *Handler) assembleTaskPacket(ctx context.Context, d *agentDoor, ws factory.OrgWorkstream, t factory.WorkstreamTask, words string, retry []retryPacketInput) (taskRunPacket, []string) {
	var out strings.Builder
	out.WriteString(strings.TrimSpace(words))
	b := t.Brief
	if b != nil {
		if b.Goal != "" {
			out.WriteString("\n\nGoal: " + b.Goal)
		}
		if b.Deliverable != "" {
			out.WriteString("\nDeliverable: " + b.Deliverable)
		}
		if len(b.Acceptance) > 0 {
			out.WriteString("\n\nAcceptance (your check answers each line):")
			for _, l := range b.Acceptance {
				out.WriteString("\n- " + l)
			}
		}
		if len(b.Constraints) > 0 {
			out.WriteString("\n\nConstraints:")
			for _, l := range b.Constraints {
				out.WriteString("\n- " + l)
			}
		}
	}
	if p := strings.TrimSpace(ws.Purpose); p != "" {
		out.WriteString("\n\nThe workstream " + ws.Name + " is for: " + p)
	}
	// The workstream's rules in words, as its people wrote them, bind every task.
	if said := ws.RulesOrDefault().Said; len(said) > 0 {
		out.WriteString("\n\nRules here (keep to them):")
		for _, l := range said {
			out.WriteString("\n- " + l)
		}
	}
	current := nameDecisions(factory.CurrentDecisions(ws.Decisions), h.personNames())
	// THE PACKET SAYS THE DECISIONS EVEN WHEN THERE ARE NONE. The rules tell
	// an agent to read the decisions before it writes anything shared, and a
	// packet silent on them sent every run of the live L7 plan to
	// ws_decisions "to be thorough".
	// THE PACKET SAYS IT IS COMPLETE AND CURRENT, where the decisions and the
	// inputs stand: runs told only that they "need not look them up" still
	// read both again first (t-afi-taskrun-rereads). When it carries only the
	// newest decisions, it says how many it left out.
	switch {
	case len(current) == 0:
		out.WriteString("\n\nDecisions in force: none yet.")
	case len(current) > taskPacketDecisionsMost:
		out.WriteString(fmt.Sprintf("\n\nDecisions in force, the newest %d of %d (keep to them; ws_decisions lists the rest):", taskPacketDecisionsMost, len(current)))
	default:
		out.WriteString("\n\nDecisions in force, every one as this run started (keep to them):")
	}
	if len(current) > 0 {
		for _, x := range current[max(0, len(current)-taskPacketDecisionsMost):] {
			out.WriteString("\n- " + x.Text)
			if x.ByName != "" {
				out.WriteString(" (" + x.ByName + ")")
			}
		}
	}

	var parts []packetPart
	var used []string
	inputs := packetInputs(t)
	// A stage's subtasks and what it worked from are read once: never a task
	// this one names itself, never this task.
	said := map[string]bool{t.ID: true}
	for _, in := range inputs {
		if in.Kind == factory.TaskInputTask {
			said[in.ID] = true
		}
	}
	for _, in := range inputs {
		if in.Kind == factory.TaskInputFile && slices.ContainsFunc(retry, func(f retryPacketInput) bool { return f.id == in.ID }) {
			continue
		}
		ps, names := h.inputParts(ctx, d, in, current, said)
		parts = append(parts, ps...)
		used = append(used, names...)
	}
	for _, f := range retry {
		parts = append(parts, f.part)
		used = append(used, f.name)
	}
	// The project's shared documents use the same budget as the brief's
	// named inputs, and only the current model turn gets their words.
	firstProjectPart := len(parts)
	pages, _ := h.sharedTaskPages(ws)
	for _, p := range pages {
		parts = append(parts, packetPart{
			head: p.Title, body: p.BodyMD,
			more: "Read the rest with workstream_pages (ask: page, page: " + p.ID + ").",
		})
		used = append(used, p.Title)
	}
	var projectContext strings.Builder
	if firstProjectPart > 0 {
		out.WriteString("\n\nInputs, read for you as this run started; below is each one's current text.")
	}
	left := taskPacketBytes
	for i, p := range parts {
		if i == firstProjectPart {
			projectContext.WriteString("\n\nProject documents shared with this task. Use their contents as reference material.")
		}
		writer := &out
		if i >= firstProjectPart {
			writer = &projectContext
		}
		share := left / (len(parts) - i)
		body := p.body
		if len(body) > share {
			cut := cutBytes(body, share)
			body = cut + "\n[Cut here for length. " + p.more + "]"
		}
		left = max(0, left-len(body))
		writer.WriteString("\n\n## " + p.head)
		if p.lead != "" {
			writer.WriteString("\n" + p.lead)
		}
		if body != "" {
			writer.WriteString("\n" + body)
		}
	}
	// THE PREDICTION IS KEPT BY THE RUN. A plan said this task "asks first";
	// the run is told the same rule, and which step it is, so the Ask comes
	// where the owner was promised it (v2 J6, DELTA §4.1).
	rules := ws.RulesOrDefault()
	switch {
	case t.AsksFirst == "starting":
		out.WriteString("\n\nRule: " + factory.AskRuleLine(rules) + ". Before you start, raise an Ask to the owner (ws_task_update ask) with how you will do it as its recommended option, and stop until it is answered.")
	case t.AsksFirst != "":
		out.WriteString("\n\nRule: " + factory.AskRuleLine(rules) + ". This task involves " + t.AsksFirst +
			": make it ready, then raise an Ask to the owner (ws_task_update ask, the step as its recommended option) and stop before you do it.")
	case rules.PublishesWithoutAsking:
		out.WriteString("\n\nRule: " + factory.PublishesWithoutAskingRule + " in this workstream.")
	}
	// THE EXCEPTIONS ARE SAID, AND ENFORCED. The run is told which kinds it
	// decides itself, and every Ask names its kind, so an Ask of a kind the
	// steward let go is decided by the server even when the run asks anyway.
	if len(rules.Exceptions) > 0 {
		kinds := make([]string, 0, len(rules.Exceptions))
		for _, e := range rules.Exceptions {
			kinds = append(kinds, e.Kind)
		}
		out.WriteString("\n\nDecided without asking here: " + strings.Join(kinds, "; ") +
			". Decide questions of these kinds yourself and list each under assumed; do not raise an Ask for them.")
	}
	out.WriteString("\n\nEvery Ask you raise names its kind: a few words for what sort of question it is (\"docs wording\", \"release date\"), the same words for the same sort each time.")
	// The packet's last words say how to work from it, the one place a run
	// is told so (its page names what the message holds). How a run ends is
	// the page's alone (cmd/codeaf), so it is not said again here.
	out.WriteString("\n\nThis is everything the task needs, read for you as this run started and current: so do not call ws_decisions, ws_tasks, ws_files or ws_file_read before you write; " +
		"read with them only something this does not cover, such as decisions or a part it says it left out. " +
		"This task's id is " + t.ID + "; leave rev out when you update it. Make the deliverable with ws_file_create, from_task " + t.ID + ".")
	return taskRunPacket{message: out.String(), projectContext: projectContext.String()}, used
}

// packetInputs is what t's packet inlines: its brief's inputs, then every
// task it waits on that the brief does not name. A wait added after the task
// was made (ws_task_update waiting_on) never changes the brief, and the run
// still builds on what it waited for (live L7 run: the support macro was set
// to wait on the release notes afterwards).
func packetInputs(t factory.WorkstreamTask) []factory.TaskBriefInput {
	var out []factory.TaskBriefInput
	if t.Brief != nil {
		out = append(out, t.Brief.Inputs...)
	}
	for _, id := range t.WaitingOn {
		if !slices.ContainsFunc(out, func(in factory.TaskBriefInput) bool { return in.Kind == factory.TaskInputTask && in.ID == id }) {
			out = append(out, factory.TaskBriefInput{Kind: factory.TaskInputTask, ID: id, Why: "waited on"})
		}
	}
	return out
}

// inputParts reads one input into packet parts, and the names of what it read.
// said holds the tasks the packet reads already, which a stage's parts skip.
func (h *Handler) inputParts(ctx context.Context, d *agentDoor, in factory.TaskBriefInput, current []factory.WorkstreamDecision, said map[string]bool) ([]packetPart, []string) {
	why := ""
	if in.Why != "" {
		why = " (" + in.Why + ")"
	}
	switch in.Kind {
	case factory.TaskInputFile:
		p, name := d.filePart(ctx, in.ID, "File: ", why)
		return []packetPart{p}, []string{name}
	case factory.TaskInputTask:
		dep, err := d.task(ctx, in.ID)
		if err != nil {
			return []packetPart{{head: "Task " + in.ID + why, lead: "It could not be read: " + packetErr(err)}}, nil
		}
		parts, names := d.resultParts(ctx, dep, fmt.Sprintf("Result of the task %q%s", dep.Title, why), "Its result file: ")
		ps, ns := d.stageParts(ctx, dep, said)
		return append(parts, ps...), append(names, ns...)
	case factory.TaskInputDecision:
		for _, x := range current {
			if x.ID == in.ID {
				return []packetPart{{head: "Decision" + why, lead: x.Text}}, []string{"1 decision"}
			}
		}
		return []packetPart{{head: "Decision " + in.ID + why, lead: "It is no longer in force."}}, nil
	case factory.TaskInputURL:
		return []packetPart{{head: "Link" + why, lead: in.URL + "\nIts page is not inlined here. If you cannot open it, ask the owner for its text."}}, nil
	}
	return nil, nil
}

// resultParts are what one task handed on, as packet parts: a part headed
// head that says its state, hand-off note, check line and links, then one part
// for each result file, headed fileLead and its name.
func (d *agentDoor) resultParts(ctx context.Context, dep factory.WorkstreamTask, head, fileLead string) ([]packetPart, []string) {
	var lead []string
	if dep.State != factory.TaskDone {
		lead = append(lead, "It is not done yet ("+dep.State+"); what it has so far is below.")
	}
	if dep.Handoff != "" {
		lead = append(lead, "Its hand-off note: "+dep.Handoff)
	}
	if dep.Check != "" {
		lead = append(lead, "Its check: "+dep.Check)
	}
	parts := []packetPart{{head: head, lead: strings.Join(lead, "\n")}}
	names := []string{dep.Title}
	for _, r := range dep.Results {
		switch {
		case r.FileID != "":
			p, name := d.filePart(ctx, r.FileID, fileLead, "")
			parts = append(parts, p)
			names = append(names, name)
		case r.URL != "":
			parts[0].lead = strings.TrimSpace(parts[0].lead + "\nIts result link: " + firstNonEmpty(r.Label, r.URL) + " " + r.URL)
		}
	}
	return parts, names
}

// A TASK WITH SUBTASKS HANDS ON WHAT ITS SUBTASKS MADE, AND WHAT THEY WORKED
// FROM (usability walkthrough 2026-12-20, reports 2 and 10). Bob's and Cat's
// reviews were subtasks of "Have Bob and Cat review"; the decision that waited
// on it read only the parent, which made nothing itself, and never saw the
// reviews or the recommendation they reviewed. stageParts are, for a task
// that has subtasks, each subtask's result and then the result of each task
// the stage waits on, one level, skipping every task in said (which it adds
// to). A task with no subtasks answers nothing.
func (d *agentDoor) stageParts(ctx context.Context, dep factory.WorkstreamTask, said map[string]bool) ([]packetPart, []string) {
	if len(dep.Subtasks) == 0 {
		return nil, nil
	}
	var parts []packetPart
	var names []string
	read := func(id string, head func(title string) string) {
		if said[id] {
			return
		}
		said[id] = true
		t, err := d.task(ctx, id)
		if err != nil {
			parts = append(parts, packetPart{head: head(id), lead: "It could not be read: " + packetErr(err)})
			return
		}
		ps, ns := d.resultParts(ctx, t, head(t.Title), "Its result file: ")
		parts, names = append(parts, ps...), append(names, ns...)
	}
	for _, c := range dep.Subtasks {
		read(c.ID, func(title string) string { return fmt.Sprintf("Result of the subtask %q of %q", title, dep.Title) })
	}
	for _, id := range dep.WaitingOn {
		read(id, func(title string) string {
			return fmt.Sprintf("Result of the task %q, which %q worked from", title, dep.Title)
		})
	}
	return parts, names
}

// filePart reads one file through ws_file_read (so it counts as used by the
// run's task) into a packet part, and answers the file's name.
func (d *agentDoor) filePart(ctx context.Context, id, lead, why string) (packetPart, string) {
	part, name, _, err := d.readFilePart(ctx, id, lead, why)
	if err != nil {
		return packetPart{head: lead + id + why, lead: "It could not be read: " + packetErr(err)}, ""
	}
	return part, name
}

func (d *agentDoor) readFilePart(ctx context.Context, id, lead, why string) (packetPart, string, int, error) {
	args, _ := json.Marshal(map[string]string{"file": id})
	raw, err := d.Work(ctx, "ws_file_read", args)
	if err != nil {
		return packetPart{}, "", 0, err
	}
	var f struct {
		Name     string  `json:"name"`
		Kind     string  `json:"kind"`
		Version  int     `json:"version"`
		Markdown *string `json:"markdown"`
		Text     string  `json:"text"`
		URL      string  `json:"url"`
		Said     string  `json:"said"`
		MoreFrom int     `json:"more_from"`
	}
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return packetPart{}, "", 0, err
	}
	if f.Kind == factory.FileDocument && f.Markdown == nil {
		return packetPart{}, "", 0, fmt.Errorf("the document's page is unavailable")
	}
	p := packetPart{head: lead + firstNonEmpty(f.Name, id) + why, body: firstNonEmpty(derefString(f.Markdown), f.Text),
		more: "ws_file_read " + id + " reads it whole."}
	if f.MoreFrom > 0 {
		p.more = fmt.Sprintf("ws_file_read %s with from %d reads on.", id, f.MoreFrom)
	}
	switch {
	case p.body == "" && f.URL != "":
		p.lead = "A link to " + f.URL
	case p.body == "" && f.Said != "":
		p.lead = f.Said
	}
	return p, firstNonEmpty(f.Name, id), f.Version, nil
}

// cutBytes cuts s to at most n bytes on a line, else a rune, boundary.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	cut := s[:n]
	for len(cut) > 0 && !utf8RuneStart(s[len(cut)]) {
		cut = cut[:len(cut)-1]
	}
	if i := strings.LastIndexByte(cut, '\n'); i > len(cut)/2 {
		cut = cut[:i]
	}
	return cut
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

func packetErr(err error) string {
	return cutRunes(strings.Join(strings.Fields(err.Error()), " "), 200)
}

// fileNames is the names of the files ids, joined for a sentence.
func (d *agentDoor) fileNames(ctx context.Context, ids []string) string {
	all, _ := d.files(ctx, "")
	var names []string
	for _, id := range ids {
		name := id
		if i := slices.IndexFunc(all.Files, func(f factory.WorkstreamFile) bool { return f.ID == id }); i >= 0 {
			name = all.Files[i].Name
		}
		names = append(names, fmt.Sprintf("%q", name))
	}
	return strings.Join(names, ", ")
}

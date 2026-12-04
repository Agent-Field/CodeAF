package appwire

import (
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/session"
)

// The work log's detail (PROTOCOL.md, "Work log detail"): the facts of every
// tool call, from which the app groups, folds, pins and tails its rows, and
// the full output of one call by line.

// The kinds of tool call.
const (
	ToolRead      = "read"
	ToolSearch    = "search"
	ToolRun       = "run"
	ToolEdit      = "edit"
	ToolWeb       = "web"
	ToolConnector = "connector"
	ToolTask      = "task"
	ToolAsksFirst = "asks_first"
	ToolOther     = "other"
)

// EventToolOutput is a followed call's new output lines.
const EventToolOutput = "tool.output"

// ToolFacts are one call's facts, on turn.tool and on its tool entry.
type ToolFacts struct {
	Kind      string     `json:"tool_kind,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	// Batch is the same on every call the agent started together.
	Batch    string `json:"batch,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	// RetriedOf is the earlier call of this turn that ran the same command.
	RetriedOf string `json:"retried_of,omitempty"`
	// RejectedBeforeRun is true only when the tool turned the call's arguments
	// away before doing any of its work, by the engine's own typed marker. It is
	// never read from the call's output, and a call that ran and failed
	// (nonzero exit, HTTP error, timeout) omits it.
	RejectedBeforeRun bool `json:"rejected_before_run,omitempty"`
	// Invoked is actual handler dispatch, not proof of a subprocess/network effect.
	Invoked bool `json:"invoked,omitempty"`
	// HarnessMade and Refused distinguish engine/permission refusals from execution failures.
	HarnessMade bool `json:"harness_made,omitempty"`
	Refused     bool `json:"refused,omitempty"`
	// MediaAttempt is true only when this exact call made at least one render
	// record with its own run and call id; render.list finds it by that pair.
	// Absent is unknown, never "no record".
	MediaAttempt bool `json:"media_attempt,omitempty"`
	// Process is the processes.list / process.changed id of the job this
	// call became, or its published kept service. Absent means the engine
	// did not make this call a job, or does not know; never inferred from
	// text a model wrote. It is set only on the end row and its tool entry.
	Process   string       `json:"process,omitempty"`
	Files     []FileChange `json:"files,omitempty"`
	Connector string       `json:"connector,omitempty"`
	Task      string       `json:"task,omitempty"`
	Ask       string       `json:"ask,omitempty"`
	Input     *ToolInput   `json:"input,omitempty"`
	// Tail is the last lines of the call's output: three while it runs, up
	// to twelve once it has ended. Lines is how many it wrote in all.
	Tail  []string `json:"tail,omitempty"`
	Lines *int     `json:"lines,omitempty"`
	// Handoff is what a team_post call delivered, read from the call's own
	// answer, and absent on every other call and one still running.
	Handoff *Handoff `json:"handoff,omitempty"`
	// Canvases are the canvases a command wrote, read from the canvas tool's
	// own answer to each write (the seq it stored and the canvas's link) in
	// the command's output: what a run changed outside the repository's files.
	// Only on a run that ended well; absent on every other call.
	Canvases []CanvasWrite `json:"canvases,omitempty"`
	// StepMeaning is the step's meaning beside its label ([FeatureTurnToolMeaning]):
	// source, found, effect and failure, each read from the call itself by
	// fixed rules (session's stepmeaning.go), never by a model, and each
	// omitted when the rules cannot read it.
	session.StepMeaning
}

// FeatureTurnToolMeaning says turn.tool rows and saved tool entries carry
// source, found, effect and failure beside label, and the turn's first acting
// row carries intent.
const FeatureTurnToolMeaning = api.FeatureTurnToolMeaning

// CanvasWrite is one canvas a command changed, and the frame (a sheet, a doc,
// a board) when the write named one.
type CanvasWrite struct {
	Canvas string `json:"canvas"`
	Frame  string `json:"frame,omitempty"`
}

// Handoff is one team_post as facts: the crew log it was written to, who it
// was for, and the log entry it became. Delivered false is a post the engine
// refused or could not write; Reason is then the engine's own words.
type Handoff struct {
	// CrewName is the name of the crew whose log holds the line, and Crew its
	// id when the engine's answer named it (a post up to the crew above).
	CrewName string `json:"crew_name,omitempty"`
	Crew     string `json:"crew,omitempty"`
	// To is "manager", "room" or a member's handle (no @).
	To string `json:"to,omitempty"`
	// Post is the log entry the line was written as and Answers the entry it
	// answers (LogLine ids); "" when the answer named none (an older build's
	// post up): such a line has nothing to open.
	Post      string `json:"post,omitempty"`
	Answers   string `json:"answers,omitempty"`
	Delivered bool   `json:"delivered"`
	Reason    string `json:"reason,omitempty"`
	// Up is a post to the manager of the crew above (the member's crew has
	// no manager of its own); FromCrew is the member's crew then.
	Up       bool   `json:"up,omitempty"`
	FromCrew string `json:"from_crew,omitempty"`
}

// ToolInput is what a call was asked to do: the command, query or path, and
// where and for how long a command may run.
type ToolInput struct {
	Cwd      string `json:"cwd,omitempty"`
	TimeoutS *int   `json:"timeout_s,omitempty"`
	Text     string `json:"text"`
}

// ToolOutputEvent is a followed call's new lines.
type ToolOutputEvent struct {
	Agent string   `json:"agent"`
	Call  string   `json:"call"`
	Lines []string `json:"lines"`
}

// ToolReader is the engine's half of the work log's output: one call's whole
// output by line, and following one call's output as it arrives.
type ToolReader interface {
	ToolOutput(agent, call string, from, limit int) (lines []string, next, total int, err error)
	FollowTool(agent, call string, follow bool) error
}

func init() {
	for name, m := range toolMethods {
		methods[name] = m
	}
}

// toolReader is the engine as a ToolReader, or a refusal.
func toolReader(e Engine, name string) (ToolReader, error) {
	r, ok := e.(ToolReader)
	if !ok {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
	}
	return r, nil
}

// toolCallParams names one call of one agent.
type toolCallParams struct {
	Agent    string `json:"agent"`
	Call     string `json:"call"`
	FromLine int    `json:"from_line"`
	Limit    int    `json:"limit"`
}

func checkToolCall(p toolCallParams, name string) (toolCallParams, error) {
	if strings.TrimSpace(p.Agent) == "" || strings.TrimSpace(p.Call) == "" {
		return p, Errorf(CodeBadParams, "%s needs an agent and a call", name)
	}
	if p.FromLine < 0 || p.Limit < 0 {
		return p, Errorf(CodeBadParams, "from_line and limit are zero or more")
	}
	return p, nil
}

// toolFollow is tools.follow or tools.unfollow.
func toolFollow(name string, follow bool) method {
	return typed(func(e Engine, p toolCallParams) (*Empty, error) {
		r, err := toolReader(e, name)
		if err != nil {
			return nil, err
		}
		p, err = checkToolCall(p, name)
		if err != nil {
			return nil, err
		}
		return done(r.FollowTool(p.Agent, p.Call, follow))
	})
}

var toolMethods = map[string]method{
	"tools.output": typed(func(e Engine, p toolCallParams) (*LinesNextLineTotalResult, error) {
		r, err := toolReader(e, "tools.output")
		if err != nil {
			return nil, err
		}
		p, err = checkToolCall(p, "tools.output")
		if err != nil {
			return nil, err
		}
		lines, next, total, err := r.ToolOutput(p.Agent, p.Call, p.FromLine, p.Limit)
		if err != nil {
			return nil, err
		}
		return &LinesNextLineTotalResult{nonNil(lines), next, total}, nil
	}),
	"tools.follow":   toolFollow("tools.follow", true),
	"tools.unfollow": toolFollow("tools.unfollow", false),
}

// The answers of this file's methods.
type (
	LinesNextLineTotalResult struct {
		Lines    []string `json:"lines"`
		NextLine int      `json:"next_line"`
		Total    int      `json:"total"`
	}
)

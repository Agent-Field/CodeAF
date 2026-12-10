package appwire

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── A RUNNER CHAT'S TURN, RUN ON THIS COMPUTER ─────────────────────────────
//
// A chat made with run_on "runner:<id>" (hello org_chat_run_on) is never
// answered by the organization's server. Its person's own computer answers
// it, here, with their own model key and the chat's model:
//
//	factory.org_chat_local_send  OrgChatLocalSendParams -> OrgChatLocalResult
//
// THE FENCE, read from the server before every quote and every run, and
// never loosened here:
//
//   - the chat is one of the caller's own (the server lists only those) and
//     its run_on names THIS computer's runner id;
//   - the pane's cannot is EXACTLY [OrgChatRunsElsewhereWords]: a read scope,
//     an archive or anything else the server says instead stops it;
//   - local_cannot (hello org_chat_run_on_caps) is present and "": a server
//     that does not say what still stops a turn here runs nothing here.
//
// Then the engine quotes the turn before it spends (an approval, as
// chats.start gives), and runs it only on that approval. What it spends is
// posted to the workstream in the caller's name. The conversation's lines
// stay on this computer.

// OrgChatRunsElsewhereWords is the pane's cannot that lets this computer run
// a runner chat's turn.
const OrgChatRunsElsewhereWords = api.ChatRunsElsewhereWords

// OrgChatLocalSendParams is one message to a runner chat. Without Approval
// the answer is an estimate; the same message with its approval runs it.
type OrgChatLocalSendParams struct {
	OrgConn
	ID       string `json:"id"`
	Chat     string `json:"chat"`
	Text     string `json:"text"`
	Approval string `json:"approval,omitempty"`
}

// OrgChatLocalTurn is the turn the engine is asked to quote or run, after
// the fence held: Model is the chat's own ("" for this computer's default).
type OrgChatLocalTurn struct {
	Connection string
	ID         string
	Chat       string
	Model      string
	Text       string
	Approval   string
	// TaskPages is the currently shared project context for a chat linked
	// to a task. It comes from the server and is separate from what was typed.
	TaskPages []api.TaskContextPage
}

// OrgChatLocalResult is the estimate, or the local agent the turn runs in.
type OrgChatLocalResult struct {
	Estimate *ChatStartEstimate `json:"estimate,omitempty"`
	Agent    string             `json:"agent,omitempty"`
}

// OrgChatLocalRunner is an engine that runs runner chats' turns. OrgRunnerID
// is this computer's runner id as the organization knows it, "" when unknown.
type OrgChatLocalRunner interface {
	OrgRunnerID() string
	RunOrgChatLocal(OrgChatLocalTurn) (OrgChatLocalResult, error)
}

// orgChatLocalRow is what the fence reads of a chat row.
type orgChatLocalRow struct {
	ID    string `json:"id"`
	RunOn string `json:"run_on"`
	Model string `json:"model"`
	Task  string `json:"task"`
}

// orgChatLocalFence is nil when this computer may run chat's turn now, else
// the refusal in words a person reads.
func orgChatLocalFence(here string, row *orgChatLocalRow, agent OrgWorkstreamAgent) error {
	switch {
	case row == nil:
		return Errorf(CodeNotFound, "that chat is not one of yours")
	case here == "" || row.RunOn != api.ChatRunOnRunnerPrefix+here:
		return Errorf(CodeConflict, "this chat does not run on this computer")
	case agent.Cannot != OrgChatRunsElsewhereWords:
		if agent.Cannot == "" {
			return Errorf(CodeConflict, "this chat does not run on this computer")
		}
		return Errorf(CodeConflict, "%s", agent.Cannot)
	case agent.LocalCannot == nil:
		return Errorf(CodeConflict, "the organization's server does not say what this chat may spend; update it first")
	case *agent.LocalCannot != "":
		return Errorf(CodeConflict, "%s", *agent.LocalCannot)
	}
	return nil
}

func init() {
	methods["factory.org_chat_local_send"] = typed(func(e Engine, p OrgChatLocalSendParams) (*OrgChatLocalResult, error) {
		runner, ok := e.(OrgChatLocalRunner)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not run organization chats")
		}
		o, err := factoryOrgOf(e, "factory.org_chat_local_send")
		if err != nil {
			return nil, err
		}
		conn, err := p.id()
		if err != nil {
			return nil, err
		}
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return nil, err
		}
		chat, err := orgChatID(p.Chat)
		if err != nil {
			return nil, err
		}
		if chat == "" {
			return nil, Errorf(CodeBadParams, "chat is required")
		}
		text := strings.TrimSpace(p.Text)
		if text == "" || len(text) > api.AgentMessageMost {
			return nil, Errorf(CodeBadParams, "text is the message, at most %d bytes", api.AgentMessageMost)
		}
		approval := strings.TrimSpace(p.Approval)
		if len(approval) > 64 {
			return nil, Errorf(CodeBadParams, "approval is the one an estimate gave")
		}

		ctx, cancel := factoryCall()
		defer cancel()
		var list struct {
			Chats []orgChatLocalRow `json:"chats"`
		}
		if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: path + "/chats"}, &list); err != nil {
			return nil, err
		}
		var row *orgChatLocalRow
		for i := range list.Chats {
			if list.Chats[i].ID == chat {
				row = &list.Chats[i]
			}
		}
		var agent OrgWorkstreamAgent
		q := url.Values{"chat": {chat}}
		if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: path + "/agent?" + q.Encode()}, &agent); err != nil {
			return nil, err
		}
		if err := orgChatLocalFence(strings.TrimSpace(runner.OrgRunnerID()), row, agent); err != nil {
			return nil, err
		}
		var taskContext api.ProjectTaskContext
		if row.Task != "" {
			var features api.Features
			if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: "/v1/features"}, &features); err != nil {
				return nil, err
			}
			if slices.Contains(features.Features, api.FeatureOrgPageTaskRead) {
				if err := o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: path + "/task-context"}, &taskContext); err != nil {
					return nil, err
				}
			}
		}
		got, err := runner.RunOrgChatLocal(OrgChatLocalTurn{
			Connection: conn, ID: strings.TrimSpace(p.ID), Chat: chat,
			Model: strings.TrimSpace(row.Model), Text: text, Approval: approval, TaskPages: taskContext.Pages,
		})
		return &got, err
	})
}

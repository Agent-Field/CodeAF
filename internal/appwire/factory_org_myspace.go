package appwire

import (
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── MY SPACE AND A PERSON'S OWN CHATS ON AN ORGANIZATION'S SERVER ──────────
//
// Inside an organization each person has their own space (factory/serve
// myspace.go): pages, canvases and chats about the organization's work, run
// on its server with its key and charged to it under their name, seen by
// them alone. The space is a workstream marked space, so its files and
// canvases are read with the workstream methods; these are the rest:
//
//	factory.org_myspace              OrgConn                  -> {workstream, limit_usd, spent_usd, at_limit?} GET /v1/myspace
//	factory.org_myspace_totals       OrgConn                  -> {month, limit_usd, people[]}   GET /v1/myspace/totals (administrators)
//	factory.org_myspace_limit_set    OrgMySpaceLimitParams    -> the totals                     PUT /v1/myspace/limit (operator)
//	factory.org_workstream_chats     OrgWorkstreamParams      -> {chats[], others[], coding[]?} GET  /v1/workstreams/{id}/chats
//	factory.org_workstream_chat_new  OrgWorkstreamChatNew     -> {id, title, state, ...}        POST /v1/workstreams/{id}/chats
//	factory.org_chat_payer           OrgChatPayerParams       -> {kind, model?, key, limit?, cannot?, admins[]} GET /v1/me/chat-payer
//
// A person's chats are private to them, like Afi's pane, and always run on
// the server. factory.org_workstream_agent, _send and _stop take chat to
// read, talk in or stop one (factory_org_agent.go). The totals name people and
// numbers only: the operator is never told what anyone's space holds.
//
// An engine that serves them says "org_myspace" in hello.

// FeatureOrgMySpace is the hello word, exactly as the desk reads it.
const FeatureOrgMySpace = "org_myspace"

// FeatureOrgChatPayer: factory.org_chat_payer answers who pays for a chat
// before the person types (api.ChatPayer). An organization's server that
// answers the route lists the same word in GET /v1/features.
const FeatureOrgChatPayer = api.FeatureOrgChatPayer

// OrgChatPayerParams names the chat whose payer is asked for: a project chat
// in Project, or in the caller's own space when Project is "", or a coding
// (hosted) chat when Coding is true. Chat names an existing one: a project
// chat's id ("ch_…") or a coding chat's ("hs_…").
type OrgChatPayerParams struct {
	OrgConn
	Project string `json:"project,omitempty"`
	Coding  bool   `json:"coding,omitempty"`
	Chat    string `json:"chat,omitempty"`
}

// orgChatPayerRequest checks a payer question and builds its query.
func orgChatPayerRequest(p OrgChatPayerParams) (OrgRequest, error) {
	query := url.Values{}
	if project := strings.TrimSpace(p.Project); project != "" {
		if p.Coding {
			return OrgRequest{}, Errorf(CodeBadParams, "a hosted chat is asked about on its own, not in a project")
		}
		project, err := orgSegment("project", project)
		if err != nil {
			return OrgRequest{}, err
		}
		query.Set("project", project)
	}
	chat := strings.TrimSpace(p.Chat)
	if p.Coding {
		query.Set("coding", "1")
		if chat != "" && !ValidHostedSessionID(chat) {
			return OrgRequest{}, Errorf(CodeBadParams, "chat is not a hosted chat this organization gave")
		}
	} else if _, err := orgChatID(chat); err != nil {
		return OrgRequest{}, err
	}
	if chat != "" {
		query.Set("chat", chat)
	}
	path := "/v1/me/chat-payer"
	if len(query) != 0 {
		path += "?" + query.Encode()
	}
	return OrgRequest{Method: http.MethodGet, Path: path}, nil
}

// OrgMySpaceLimitParams is the operator's monthly limit for every space.
type OrgMySpaceLimitParams struct {
	OrgConn
	LimitUSD float64 `json:"limit_usd"`
}

// OrgMonthlyCapParams requires an explicit amount. Zero pauses new spend.
type OrgMonthlyCapParams struct {
	OrgConn
	LimitUSD *float64 `json:"limit_usd"`
}

// OrgWorkstreamChatNew makes one of the caller's own chats in a workstream.
type OrgWorkstreamChatNew struct {
	OrgConn
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Task  string `json:"task,omitempty"`
	// Agent is a named agent to talk to instead of Afi ("org_agents").
	Agent string `json:"agent,omitempty"`
	// DayCapUSD is the chat's own daily cap, more than 0 and at most 1000
	// USD (hello org_chat_day_cap). It only adds a limit: every other one
	// still applies.
	DayCapUSD *float64 `json:"day_cap_usd,omitempty"`
	// Skills, when sent, are the organization skills the chat keeps in place
	// of the organization's new-chat defaults; [] keeps none
	// ([FeatureOrgChatNewSkills]).
	Skills *[]string `json:"skills,omitempty"`
	// Model is the model the chat answers on, "" for the server's
	// ("org_chat_model"). The server's model route rules still apply.
	Model string `json:"model,omitempty"`
	// RunOn is where the chat runs: "server" or "" for the organization's
	// server, "runner:<id>" for one of the caller's own computers
	// ("org_chat_run_on").
	RunOn string `json:"run_on,omitempty"`
}

// FeatureOrgChatDayCap: factory.org_workstream_chat_new takes day_cap_usd,
// and each chat carries it back.
const FeatureOrgChatDayCap = "org_chat_day_cap"

// OrgChatNewSkillsMost is how many skills a chat may be started with.
const OrgChatNewSkillsMost = 64

// orgChatPattern is a chat id as the server makes it.
var orgChatPattern = regexp.MustCompile(`^ch_[0-9A-Za-z]{26}$`)

// orgChatID checks a chat id a caller sent; "" is Afi's conversation.
func orgChatID(chat string) (string, error) {
	chat = strings.TrimSpace(chat)
	if chat != "" && !orgChatPattern.MatchString(chat) {
		return "", Errorf(CodeBadParams, "chat is not a chat this organization gave")
	}
	return chat, nil
}

// FeatureChatHiddenCount: a workstream's chat list carries hidden, how many
// of the others' chats the caller may not see.
const FeatureChatHiddenCount = "chat_hidden_count"

// FeatureOrgChatNewSkills: factory.org_workstream_chat_new takes skills, the
// organization skills a new chat keeps instead of the new-chat defaults.
const FeatureOrgChatNewSkills = "org_chat_new_skills"

func withFactoryOrgMySpaceFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryOrg); ok {
		hello = withFeature(hello, FeatureOrgMySpace)
		hello = withFeature(hello, FeatureOrgChatPayer)
		hello = withFeature(hello, FeatureSpendingScopeLimits)
		hello = withFeature(hello, FeatureOrgSpendLedger)
		hello = withFeature(hello, FeatureCrewMonthlyLimits)
		hello = withFeature(hello, FeatureProjectAtCapChoice)
		hello = withFeature(hello, FeatureProjectSettings)
		hello = withFeature(hello, FeatureProjectAgentReadScope)
		hello = withFeature(hello, FeatureProjectFactoryPolicy)
		hello = withFeature(hello, FeatureProjectProofRouting)
		hello = withFeature(hello, FeatureOrgChatTransitions)
		hello = withFeature(hello, "org_chat_delete")
		hello = withFeature(hello, api.FeatureChatAlwaysOff)
		hello = withFeature(hello, api.FeatureWorkChatCounts)
		hello = withFeature(hello, FeatureChatHiddenCount)
		hello = withFeature(hello, FeatureOrgCodingChatProject)
		hello = withFeature(hello, FeatureOrgChatDayCap)
		hello = withFeature(hello, FeatureOrgChatNewSkills)
		hello = withFeature(hello, api.FeatureChatLiveTool)
		hello = withFeature(hello, api.FeatureChatMessageFiles)
	}
	return hello
}

func init() {
	raw := func(name string, build func(OrgConn) (OrgRequest, error)) method {
		return orgMethod[OrgConn, json.RawMessage](name, build)
	}
	const capRead = "factory.org_monthly_cap"
	methods[capRead] = orgMethod[OrgConn, api.OrgMonthlyCap](capRead, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/org/monthly-cap"}, nil
	})
	const capSet = "factory.org_monthly_cap_set"
	methods[capSet] = orgMethod[OrgMonthlyCapParams, api.OrgMonthlyCap](capSet, func(p OrgMonthlyCapParams) (OrgRequest, error) {
		if p.LimitUSD == nil || math.IsNaN(*p.LimitUSD) || *p.LimitUSD < 0 || *p.LimitUSD > api.OrgMonthlyCapMaxUSD {
			return OrgRequest{}, Errorf(CodeBadParams, "limit_usd must be between 0 and 1000000")
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/org/monthly-cap", Body: api.OrgMonthlyCapPut{LimitUSD: p.LimitUSD}}, nil
	})
	const counts = "factory.org_work_chat_counts"
	methods[counts] = orgMethod[OrgConn, api.WorkChatCounts](counts, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/workstreams/chat-counts"}, nil
	})
	methods["factory.org_myspace"] = raw("factory.org_myspace", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/myspace"}, nil
	})
	methods["factory.org_chat_payer"] = orgMethod[OrgChatPayerParams, json.RawMessage]("factory.org_chat_payer", orgChatPayerRequest)
	methods["factory.org_myspace_totals"] = raw("factory.org_myspace_totals", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/myspace/totals"}, nil
	})
	methods["factory.org_myspace_limit_set"] = orgMethod[OrgMySpaceLimitParams, json.RawMessage]("factory.org_myspace_limit_set", func(p OrgMySpaceLimitParams) (OrgRequest, error) {
		if math.IsNaN(p.LimitUSD) || p.LimitUSD < 0 || p.LimitUSD > 10000 {
			return OrgRequest{}, Errorf(CodeBadParams, "limit_usd is 0 to 10000")
		}
		return OrgRequest{Method: http.MethodPut, Path: "/v1/myspace/limit", Body: map[string]float64{"limit_usd": p.LimitUSD}}, nil
	})
	methods["factory.org_workstream_chats"] = orgMethod[OrgWorkstreamParams, json.RawMessage]("factory.org_workstream_chats", func(p OrgWorkstreamParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		return OrgRequest{Method: http.MethodGet, Path: path + "/chats"}, err
	})
	methods["factory.org_workstream_chat_new"] = orgMethod[OrgWorkstreamChatNew, json.RawMessage]("factory.org_workstream_chat_new", func(p OrgWorkstreamChatNew) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		title := strings.Join(strings.Fields(p.Title), " ")
		if len(title) > 120 {
			return OrgRequest{}, Errorf(CodeBadParams, "title is at most 120 bytes")
		}
		body := map[string]any{}
		if title != "" {
			body["title"] = title
		}
		if task := strings.TrimSpace(p.Task); task != "" {
			if _, err := orgSegment("task", task); err != nil {
				return OrgRequest{}, err
			}
			body["task"] = task
		}
		if c := p.DayCapUSD; c != nil {
			if math.IsNaN(*c) || *c <= 0 || *c > api.AgentChatDayCapMostUSD {
				return OrgRequest{}, Errorf(CodeBadParams, "day_cap_usd is more than 0 and at most 1000")
			}
			body["day_cap_usd"] = *c
		}
		if agent := strings.TrimSpace(p.Agent); agent != "" {
			if _, err := orgSegment("agent", agent); err != nil {
				return OrgRequest{}, err
			}
			body["agent"] = agent
		}
		if p.Skills != nil {
			if len(*p.Skills) > OrgChatNewSkillsMost {
				return OrgRequest{}, Errorf(CodeBadParams, "skills is at most %d", OrgChatNewSkillsMost)
			}
			skills := make([]string, 0, len(*p.Skills))
			for _, id := range *p.Skills {
				id, err := orgSegment("skills", id)
				if err != nil {
					return OrgRequest{}, err
				}
				skills = append(skills, id)
			}
			body["skills"] = skills
		}
		if model := strings.TrimSpace(p.Model); model != "" {
			if len(model) > 200 || strings.ContainsFunc(model, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
				return OrgRequest{}, Errorf(CodeBadParams, "model is a model id of at most 200 characters with no spaces")
			}
			body["model"] = model
		}
		if runOn := strings.TrimSpace(p.RunOn); runOn != "" {
			id, isRunner := strings.CutPrefix(runOn, api.ChatRunOnRunnerPrefix)
			if runOn != api.ChatRunOnServer && (!isRunner || id == "" || len(id) > 200 || strings.ContainsFunc(id, func(r rune) bool { return r <= ' ' || r == 0x7f })) {
				return OrgRequest{}, Errorf(CodeBadParams, `run_on is "server" or "runner:<id>"`)
			}
			body["run_on"] = runOn
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/chats", Body: body}, nil
	})
}

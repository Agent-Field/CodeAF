package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgChatRunOn says factory.org_workstream_chat_new takes run_on
// ("server" or "runner:<id>", one of the caller's own computers) and chat
// rows carry it.
const FeatureOrgChatRunOn = "org_chat_run_on"

// FeatureOrgTaskChat links a private runner chat to its owner's assigned task.
const FeatureOrgTaskChat = api.FeatureOrgTaskChat

// Hello words of big-work3 lane w4. Add a line to the hook below for each
// new word, keyed on the interface the engine must implement.
func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatRunOn)
			hello = withFeature(hello, FeatureOrgTaskChat)
		}
		return hello
	})
}

// FeatureOrgChatParts says factory.org_workstream_chats rows carry parts:
// [{part, model}], the model each part of the chat uses.
const FeatureOrgChatParts = "org_chat_parts"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatParts)
		}
		return hello
	})
}

// FeatureOrgChatRunOnCaps says factory.org_workstream_agent answers
// local_cannot for a chat run on the caller's own computer: what still stops
// a turn there.
const FeatureOrgChatRunOnCaps = "org_chat_run_on_caps"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatRunOnCaps)
		}
		return hello
	})
}

// FeatureOrgChatLocalTurns says this engine runs a run_on chat's turns end to
// end: factory.org_chat_local_send quotes and runs them inside the fence, and
// what each turn spends is posted to the workstream with the chat's id. The
// desk offers "This computer" only while it is said.
const FeatureOrgChatLocalTurns = "org_chat_local_turns"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		_, org := e.(FactoryOrg)
		if _, runs := e.(OrgChatLocalRunner); org && runs {
			hello = withFeature(hello, FeatureOrgChatLocalTurns)
		}
		return hello
	})
}

// FeatureOrgChatLocalWorkspace says factory.org_chat_local_send runs a chat's
// turns in a project folder the desk names: a new chat's send carries
// workspace (an absolute folder; never none, the home folder, a disk's root
// or a system folder), the estimate answers the folder it will run in
// (workspace, home_folder for a chat kept in the home folder) and terms, and
// a chat whose kept folder is gone answers folder_missing. A new chat whose
// send carries no workspace (a desk older than this word) runs in its
// project's own folder under WorkAF/Projects in the home folder, made if it is
// missing, as the desk would propose it; it is never refused for that, nor run
// in the home folder itself.
const FeatureOrgChatLocalWorkspace = "org_chat_local_workspace"

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		_, org := e.(FactoryOrg)
		if _, runs := e.(OrgChatLocalRunner); org && runs {
			hello = withFeature(hello, FeatureOrgChatLocalWorkspace)
		}
		return hello
	})
}

// FeatureOrgChatRunOnState says factory.org_chat_state_set exists: a runner
// chat's computer says it is working or idle, and its rows read that.
const FeatureOrgChatRunOnState = "org_chat_run_on_state"

// OrgChatStateParams is what a runner chat's computer says of it.
type OrgChatStateParams struct {
	OrgConn
	ID    string `json:"id"`
	Chat  string `json:"chat"`
	State string `json:"state"`
}

// OrgChatState is the state kept, and how many seconds a working lasts
// unless said again.
type OrgChatState struct {
	State string `json:"state"`
	TTL   int    `json:"ttl_s,omitempty"`
}

func init() {
	bigWork3Hooks = append(bigWork3Hooks, func(hello Hello, e Engine) Hello {
		if _, ok := e.(FactoryOrg); ok {
			hello = withFeature(hello, FeatureOrgChatRunOnState)
		}
		return hello
	})
	methods["factory.org_chat_state_set"] = orgMethod[OrgChatStateParams, OrgChatState]("factory.org_chat_state_set", func(p OrgChatStateParams) (OrgRequest, error) {
		path, err := orgWorkstreamPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		chat, err := orgChatID(p.Chat)
		if err != nil {
			return OrgRequest{}, err
		}
		if chat == "" {
			return OrgRequest{}, Errorf(CodeBadParams, "chat is required")
		}
		if p.State != "working" && p.State != "idle" {
			return OrgRequest{}, Errorf(CodeBadParams, `state is "working" or "idle"`)
		}
		return OrgRequest{Method: http.MethodPost, Path: path + "/chats/" + chat + "/state", Body: map[string]string{"state": p.State}}, nil
	})
}

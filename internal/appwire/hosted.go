package appwire

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// FeatureAgentsHosted tells the app it can work with chats on its organization's server.
const FeatureAgentsHosted = "agents.hosted"

// The hello words for what a chat on an organization's server takes beyond
// [FeatureAgentsHosted]. An engine says each only when it has that door
// ([HostedFileEngine], [HostedChatDoors]). The organization still has its
// say: its server and the computer a chat runs on may be older than this
// engine, and then the door answers with that computer's refusal.
const (
	// FeatureHostedFiles is agents.hosted_files: the chat's files listed,
	// uploaded, previewed, saved and archived.
	FeatureHostedFiles = "agents.hosted_files"
	// FeatureHostedAttachments is files with a hosted message:
	// attachments.add and attachments.remove on a hosted chat, and attachments
	// on agents.create with org and on agents.send.
	FeatureHostedAttachments = "agents.hosted.attachments"
	// FeatureHostedQueue is a message sent while the chat's turn runs:
	// agents.send with a client_id keeps it, queue.changed lists what waits,
	// and it is sent when the turn ends.
	FeatureHostedQueue = "agents.hosted.queue"
	// FeatureHostedModels is the organization's models for a hosted chat:
	// hosting.models and hosting.default_model in agents.hosted_list, model
	// on agents.create with org, and agents.set_model on a hosted chat.
	FeatureHostedModels = "agents.hosted.models"
	// FeatureHostedDelete is agents.delete on a hosted chat: the chat is
	// deleted on its server, for whoever the server lets.
	FeatureHostedDelete = "agents.hosted.delete"
	// FeatureHostedProject is a hosted chat started in a project: workstream
	// on agents.create with org files the new chat there in the same call,
	// and hosted.workstream on each agents.hosted_list row is the project the
	// chat is filed in. It is the record factory.org_hosted_project reads and
	// factory.org_hosted_file changes (FeatureOrgCodingChatProject).
	FeatureHostedProject = "agents.hosted.project"
	// FeatureHostedCaller is caller on agents.create with org: the account a
	// start was tried as. The engine checks that the sign-in it uses names
	// that account, for its own record of the start and again for the wire the
	// first message goes on, and sends nothing otherwise
	// ([HostedCallerChanged]).
	FeatureHostedCaller = "agents.hosted.caller"
)

// ReasonHostedChatMade is [HostedChatMade]'s reason.
const ReasonHostedChatMade = "chat_made"

// ReasonHostedCreateUnconfirmed is [HostedCreateUnconfirmed]'s reason.
const ReasonHostedCreateUnconfirmed = "create_unconfirmed"

// HostedCreateUnconfirmed is the Detail of an agents.create with org that
// made nothing because an earlier try under the same operation may already
// have made the chat, on a server that keeps no create keys, and its list
// shows a chat made since that try. Nothing is made until the caller looks:
// a try with resend makes a new chat.
type HostedCreateUnconfirmed struct {
	Reason string `json:"reason"`
}

// ReasonHostedCallerChanged is [HostedCallerChanged]'s reason.
const ReasonHostedCallerChanged = "caller_changed"

// HostedCallerChanged is the Detail of an agents.create with org and caller
// that was refused because the sign-in the engine holds for the organization
// names another account than caller, by the server's own answer to that very
// sign-in. Nothing was looked up, made or sent. A refreshed sign-in for the
// same account is not a change.
type HostedCallerChanged struct {
	Reason string `json:"reason"`
}

// HostedChatMade is the Detail of an agents.create with org that failed
// after the organization's server made the chat: attaching to it or sending
// its first message did not finish. The error's code and message are that
// step's own. The chat exists and keeps whatever its first message did, so a
// caller keeps the draft and sends again with chat set to Agent, the same
// client_id and the same workstream ([CreateAsk.Chat]), which makes no second
// chat and runs the message at most once.
type HostedChatMade struct {
	Reason string `json:"reason"`
	// Agent is the chat's id (hs_…_<org>), as agents.create would answer it.
	Agent string `json:"agent"`
	// Misplaced is a chat that is not in the project the create asked for
	// (Workstream is where it is, "" for no project). Nothing was attached or
	// sent. Sending again sends nothing until the chat is where it was asked
	// to be: the person moves it, opens it, sends again to where it is now,
	// or starts another chat. A Workstream equal to the one asked for is a
	// chat moved somewhere its sender cannot see, which is never named.
	Misplaced bool `json:"misplaced,omitempty"`
	// Workstream is the project a Misplaced chat is in, "" for none.
	Workstream string `json:"workstream,omitempty"`
	// Unconfirmed is a first message that may have reached the chat, on a
	// session host that keeps no message ids, so whether it did cannot be
	// checked by its client_id. Sending again with the same client_id never
	// sends it a second time on its own: the engine reads the chat first and
	// sends only when the chat shows nothing from the person, or when the
	// caller asks again with resend ([CreateAsk.Resend]).
	Unconfirmed bool `json:"unconfirmed,omitempty"`
}

// hostedDoorWords are the words a [HostedChatDoors] engine may say.
var hostedDoorWords = []string{FeatureHostedAttachments, FeatureHostedQueue, FeatureHostedModels, FeatureHostedDelete, FeatureHostedProject, FeatureHostedCaller}

// HostedChatDoors is an engine whose hosted chats take more than a message:
// it names which of the hosted words above its doors serve.
type HostedChatDoors interface {
	HostedChatDoors() []string
}

// HostedChats is the optional engine capability for organization chats.
type HostedChats interface {
	HostedList(org string) (HostedListResult, error)
}

// HostedListResult carries the organization's chats and its server's hosting policy.
type HostedListResult struct {
	Agents    []Agent                    `json:"agents"`
	Available bool                       `json:"available"`
	Hosting   map[string]json.RawMessage `json:"hosting,omitzero"`
}

// HostedFacts describes the caller's access to a chat on their organization's server.
type HostedFacts struct {
	Workstream string   `json:"workstream,omitempty"`
	Org        string   `json:"org"`
	Session    string   `json:"session"`
	Owner      string   `json:"owner,omitempty"`
	OwnerName  string   `json:"owner_name,omitempty"`
	Role       string   `json:"role,omitempty"`
	Verbs      []string `json:"verbs"`
	Note       string   `json:"note,omitempty"`
}

const (
	hostedSessionPrefix = "hs_"
	hostedSessionIDSize = len(hostedSessionPrefix) + 24
)

var hostedConnectionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidHostedSessionID checks a server's chat name before using it in a path.
func ValidHostedSessionID(session string) bool {
	if len(session) != hostedSessionIDSize || !strings.HasPrefix(session, hostedSessionPrefix) {
		return false
	}
	for _, c := range session[len(hostedSessionPrefix):] {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// HostedAgentID joins a server's chat name and the connection through which it is reached.
func HostedAgentID(session, connection string) string { return session + "_" + connection }

// ParseHostedAgentID reads the fixed-length session prefix because both names may contain underscores.
func ParseHostedAgentID(id string) (session, connection string, ok bool) {
	if len(id) <= hostedSessionIDSize || id[hostedSessionIDSize] != '_' {
		return "", "", false
	}
	session, connection = id[:hostedSessionIDSize], id[hostedSessionIDSize+1:]
	if !ValidHostedSessionID(session) || !hostedConnectionID.MatchString(connection) {
		return "", "", false
	}
	return session, connection, true
}

func withHostedFeatures(hello Hello, e Engine) Hello {
	if _, ok := e.(HostedChats); !ok {
		return hello
	}
	hello = withFeature(hello, FeatureAgentsHosted)
	if _, ok := e.(HostedFileEngine); ok {
		hello = withFeature(hello, FeatureHostedFiles)
	}
	if doors, ok := e.(HostedChatDoors); ok {
		said := doors.HostedChatDoors()
		for _, word := range hostedDoorWords {
			if slices.Contains(said, word) {
				hello = withFeature(hello, word)
			}
		}
	}
	return hello
}

func init() {
	methods["agents.hosted_list"] = typed(func(e Engine, p struct {
		Org string `json:"org"`
	}) (*HostedListResult, error) {
		hosted, ok := e.(HostedChats)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve agents.hosted_list")
		}
		if _, err := required("org", p.Org); err != nil {
			return nil, err
		}
		result, err := hosted.HostedList(p.Org)
		result.Agents = nonNil(result.Agents)
		return &result, err
	})
}

// hostedActionRefuser keeps local-only methods from interpreting a hosted id as a
// local folder, process, or inventory reference. The backend names the host.
type hostedActionRefuser interface {
	RefuseHostedAction(org string) error
}

func hostedActionRefusal(e Engine, name string, raw json.RawMessage) error {
	switch name {
	case "agents.open", "agents.entries", "agents.send", "agents.set_model", "agents.stop", "agents.close", "agents.delete", "agents.hosted_files",
		"attachments.add", "attachments.remove", "asks.list", "asks.answer", MethodAnswerSecret:
		return nil
	case "agents.create":
		// A create with org is the organization's own: its chat is a hosted id
		// by design (CreateAsk.Chat), and the backend checks it is org's.
		var ask struct {
			Org string `json:"org"`
		}
		if json.Unmarshal(raw, &ask) == nil && ask.Org != "" {
			return nil
		}
	}
	door, ok := e.(hostedActionRefuser)
	if !ok || (!bytes.Contains(raw, []byte(hostedSessionPrefix)) && !bytes.Contains(raw, []byte(`\u`))) {
		return nil
	}
	var params map[string]any
	if json.Unmarshal(raw, &params) != nil {
		return nil
	}
	if org := hostedActionOrg(params); org != "" {
		return door.RefuseHostedAction(org)
	}
	return nil
}

func hostedActionOrg(params map[string]any) string {
	for name, value := range params {
		switch strings.ToLower(name) {
		case "id", "ids", "agent", "agents", "manager", "member", "members", "owner", "chat", "chats",
			"cell", "session", "session_id", "local_agent", "run_agent", "agent_id", "from_chat":
			if org := hostedActionReference(value); org != "" {
				return org
			}
		}
		// Batches and resource references can carry the agent inside another object.
		switch nested := value.(type) {
		case map[string]any:
			if org := hostedActionOrg(nested); org != "" {
				return org
			}
		case []any:
			for _, item := range nested {
				if object, ok := item.(map[string]any); ok {
					if org := hostedActionOrg(object); org != "" {
						return org
					}
				}
			}
		}
	}
	return ""
}

func hostedActionReference(value any) string {
	switch refs := value.(type) {
	case string:
		_, org, _ := ParseHostedAgentID(refs)
		return org
	case []any:
		for _, ref := range refs {
			if org := hostedActionReference(ref); org != "" {
				return org
			}
		}
	}
	return ""
}

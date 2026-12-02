package appwire

// FeatureRolesFromChat names an engine that serves roles.from_chat.
const FeatureRolesFromChat = "roles.from_chat"

// FeatureRolesFromChatSetup says roles.from_chat also carries the chat's
// attached skills and its own per-chat spend limit (budget_usd).
const FeatureRolesFromChatSetup = "roles.from_chat_setup"

// RoleFromChatter reads a chat's own setup as an unsaved role draft.
type RoleFromChatter interface {
	RoleFromChat(chat string) (RoleCreate, error)
}

func init() {
	// roles.from_chat {chat} answers a role DRAFT copied from that chat's own
	// setup: its title as the name, its model, effort, approval posture and
	// folder. Nothing is saved and no model is asked; the person writes the
	// instructions and saves it with roles.create.
	methods["roles.from_chat"] = typed(func(e Engine, p struct {
		Chat string `json:"chat"`
	}) (*RoleCreate, error) {
		if p.Chat == "" || len(p.Chat) > 128 {
			return nil, Errorf(CodeBadParams, "roles.from_chat needs a chat id")
		}
		r, ok := e.(RoleFromChatter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine cannot draft a role from a chat")
		}
		out, err := r.RoleFromChat(p.Chat)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

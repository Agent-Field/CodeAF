package appwire

import (
	"path/filepath"
	"strings"
)

// ── HOW OFTEN A CHAT'S SETUP WAS USED (EL4 "used 4 times like this") ──
//
//	roles.like_count  RoleLikeParams -> RoleLikeCount
//
// The count a "Save … as a role" offer shows: the person's own chats on this
// computer set up like the given one, the same model in the same folder,
// itself included, archived ones too. Chats an agent, an app or the factory
// started, and organization chats, are not the person's use. A chat with no
// model yet is like nothing (count 0). It reads the chat list only.

// FeatureRoleLikeCount is the hello word for roles.like_count.
const FeatureRoleLikeCount = "roles.like_count"

type RoleLikeParams struct {
	Chat string `json:"chat"`
}

// RoleLikeCount is the count and the setup it matched on.
type RoleLikeCount struct {
	Chat      string `json:"chat"`
	Count     int    `json:"count"`
	Model     string `json:"model,omitempty"`
	Workspace string `json:"workspace,omitempty"`
}

func personsOwnChat(a Agent) bool {
	return !a.FactoryOwned && a.Hosted == nil && (a.CreatedBy == "" || a.CreatedBy == "person")
}

func cleanFolder(w string) string {
	if strings.TrimSpace(w) == "" {
		return ""
	}
	return filepath.Clean(w)
}

// CountChatsLike counts the chats in all set up like chat; ok is false when
// all has no chat with that id.
func CountChatsLike(chat string, all []Agent) (RoleLikeCount, bool) {
	out := RoleLikeCount{Chat: chat}
	var given *Agent
	for i := range all {
		if all[i].ID == chat {
			given = &all[i]
			break
		}
	}
	if given == nil {
		return out, false
	}
	out.Model, out.Workspace = given.Model, cleanFolder(given.Workspace)
	if out.Model == "" {
		return out, true
	}
	for _, a := range all {
		if a.Model == out.Model && cleanFolder(a.Workspace) == out.Workspace && (a.ID == chat || personsOwnChat(a)) {
			out.Count++
		}
	}
	return out, true
}

func withRoleLikeCountFeature(h Hello, e Engine) Hello {
	if _, ok := e.(RoleLibrary); ok {
		h = withFeature(h, FeatureRoleLikeCount)
	}
	return h
}

func init() {
	methods["roles.like_count"] = typed(func(e Engine, p RoleLikeParams) (*RoleLikeCount, error) {
		if _, ok := e.(RoleLibrary); !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine keeps no roles")
		}
		chat := strings.TrimSpace(p.Chat)
		if chat == "" {
			return nil, Errorf(CodeBadParams, "name the chat")
		}
		all, err := e.ListAgents("")
		if err != nil {
			return nil, err
		}
		out, ok := CountChatsLike(chat, all)
		if !ok {
			return nil, Errorf(CodeNotFound, "no chat %s here", chat)
		}
		return &out, nil
	})
}

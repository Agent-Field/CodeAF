package api

// ResourcePeople is GET /v1/resources/{kind}/{id}/people: the people a
// caller who can view the resource may address in it — its owner and every
// person a share or live grant names, a team's members included — as they are
// now: someone who left the organization is not listed. A whole-organization
// grant names nobody in particular and adds no one.
type ResourcePeople struct {
	People []ResourcePerson `json:"people"`
}

// ResourcePerson is one of them: their handle, the name and picture they
// signed in with when known, and their role on the resource.
type ResourcePerson struct {
	Handle    string `json:"handle"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Role      string `json:"role"`
	Owner     bool   `json:"owner,omitempty"`
}

// ChatMention is POST /v1/resources/chat/{id}/mentions: Message is the
// sender's own id for the message, Mentions the handles it names.
type ChatMention struct {
	Message  string   `json:"message"`
	Mentions []string `json:"mentions"`
}

// ChatMentionResult says who was told now, who had been told of this message
// already, and who was not told because they cannot view the chat.
type ChatMentionResult struct {
	Told    []string `json:"told"`
	Already []string `json:"already"`
	Skipped []string `json:"skipped"`
}

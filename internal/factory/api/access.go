package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

type OrgPolicy = acl.Policy
type ResourceRef = acl.Resource
type AccessSubject = acl.Subject
type AccessPrincipal = acl.Principal
type AccessGrant = acl.Grant
type AccessAudience = acl.Audience

type OrgResource struct {
	ResourceRef
	Parent     *ResourceRef     `json:"parent,omitempty"`
	Owner      AccessSubject    `json:"owner"`
	Label      string           `json:"label,omitempty"`
	Visibility string           `json:"visibility"`
	MyRole     string           `json:"my_role"`
	MyVerbs    []string         `json:"my_verbs"`
	CreatedBy  *AccessPrincipal `json:"created_by,omitempty"`
	CreatedAt  *time.Time       `json:"created_at,omitempty"`
}

type ResourceList struct {
	Resources []OrgResource `json:"resources"`
}

type ResourceNew struct {
	Kind   string `json:"kind"`
	Parent string `json:"parent"`
	Label  string `json:"label"`
}

type GrantTuple struct {
	AccessGrant
	Source string `json:"source"`
	Live   bool   `json:"live"`
}

type ResourceGrants struct {
	Resource ResourceRef  `json:"resource"`
	Grants   []GrantTuple `json:"grants"`
}

type GrantNew struct {
	Subject   AccessSubject `json:"subject"`
	Role      string        `json:"role"`
	ExpiresAt *time.Time    `json:"expires_at,omitempty"`
	Note      string        `json:"note,omitempty"`
}

type GrantPreview struct {
	Gains          []string       `json:"gains"`
	Loses          []string       `json:"loses"`
	AudienceBefore AccessAudience `json:"audience_before"`
	AudienceAfter  AccessAudience `json:"audience_after"`
}

type OrgPolicyChanged struct {
	Rev int    `json:"rev"`
	By  string `json:"by,omitempty"`
}

type ResourceChanged = ResourceRef

// ResourceMove asks to move an item into another space: To is the id of a
// workstream, or of the caller's own space.
type ResourceMove struct {
	To           string `json:"to"`
	Include      string `json:"include,omitempty"`
	ExpectedFrom string `json:"expected_from,omitempty"`
	Rev          string `json:"rev,omitempty"`
}

const (
	FeatureChatMoveOutputs = "org_chat_move_outputs"
	MoveChatOnly           = "chat"
	MoveChatWithOutputs    = "chat_tasks_files"
)

type ChatMovePreview struct {
	TaskCount      int    `json:"task_count"`
	FileCount      int    `json:"file_count"`
	CanMoveOutputs bool   `json:"can_move_outputs"`
	Rev            string `json:"rev"`
}

type ChatMoveLocations struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type ChatMoveResult struct {
	From       string `json:"from"`
	To         string `json:"to"`
	MovedTasks int    `json:"moved_tasks"`
	MovedFiles int    `json:"moved_files"`
	UndoToken  string `json:"undo_token"`
}

type ChatMoveUndo struct {
	Token string `json:"token"`
}

// ResourceMoved answers a move with the item as it now stands and the item's
// own grants that were dropped because the destination is private.
type ResourceMoved struct {
	Resource    OrgResource  `json:"resource"`
	Dropped     []GrantTuple `json:"dropped"`
	AgentUsable *bool        `json:"agent_usable,omitempty"`
	AgentWords  string       `json:"agent_words,omitempty"`
}

// SessionTranscript carries only the public read fields of a conversation.
type SessionTranscript struct {
	ResourceRef
	State   string       `json:"state"`
	Seq     int          `json:"seq"`
	Entries []AgentEntry `json:"entries"`
}

// ConversationShareNew names the member who may view a read-only copy.
type ConversationShareNew struct {
	Recipient string `json:"recipient"`
}

// ConversationShare is a fixed copy of its owner's conversation for one member.
type ConversationShare struct {
	ID        string     `json:"id"`
	Owner     string     `json:"owner"`
	Recipient string     `json:"recipient"`
	Title     string     `json:"title,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

const FeatureConversationShareList = "org_conversation_share_list"
const ConversationShareListMax = 100

type ConversationShareList struct {
	Shares     []ConversationShare `json:"shares"`
	NextCursor string              `json:"next_cursor,omitempty"`
}

// SharedConversationLine is a visible person or agent message in the copy.
type SharedConversationLine struct {
	At   string `json:"at"`
	Kind string `json:"kind" enum:"person,agent"`
	Text string `json:"text"`
}

// ConversationShareView is what the owner and recipient can read.
type ConversationShareView struct {
	Share   ConversationShare        `json:"share"`
	Entries []SharedConversationLine `json:"entries"`
}

// LocalConversationShareNew is a client-held snapshot uploaded by the member
// who owns the resulting copy. It cannot name an existing server resource.
type LocalConversationShareNew struct {
	Recipient string                   `json:"recipient"`
	Title     string                   `json:"title,omitempty"`
	Entries   []SharedConversationLine `json:"entries"`
}

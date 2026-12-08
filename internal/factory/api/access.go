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
	// Unavailable is [ReasonSourceUnavailable] on a hosted chat whose record
	// the reader may manage and whose content is closed to them. Absent
	// otherwise.
	Unavailable string `json:"unavailable,omitempty"`
}

// ReasonSourceUnavailable is the reason on the 403 that refuses a hosted
// chat's owner, or someone who holds manage on it, what the chat holds (its
// conversation, files and project) or sharing it further, because the chat
// read something they can no longer open. The error says which kind of thing,
// never which one. They can still read the chat's record, list and remove its
// grants and delete it. Anyone else who cannot open a source is answered as if
// the chat did not exist.
const ReasonSourceUnavailable = "source_unavailable"

// ReasonGrantGone is the reason on the 404 that answers DELETE
// /v1/resources/{kind}/{id}/grants/{grant} when the item was found and the
// caller reaches it, but the grant is not on it: it was never there, or
// another removal took the row first. Only then is the grant known to be gone.
// A 404 without it is the resource's own ("resource not found": the item is
// missing, or the caller can no longer view it), and says nothing about the
// grant.
const ReasonGrantGone = "grant_gone"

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

// FeatureOrgAccessBatch is one conditional access write: POST
// /v1/resources/{kind}/{id}/grants/batch takes a [GrantBatch], and every
// write in it lands in one transaction, or none does. Each [GrantExpect] must
// still hold when it is written; when one does not, or a grant to remove is
// gone, the answer is 412 and nothing is written, so a client reads the item
// again before it decides anything else. An Undo that puts access back is
// written this way: a revocation between its read and its write is refused
// there, never found after older access is already back.
const FeatureOrgAccessBatch = "org_access_batch"

// FeatureOrgAccessExact says the batch takes the expectations
// [GrantExpect.Exact] adds, and a [GrantExpect.Share] and [GrantBatch.Shares]
// on a canvas. A server from before it refuses each (its decode takes no
// unknown field; a canvas share it answers 422), and an engine from before it
// drops Exact on the way: a client sends them only where both the server's
// /v1/features and the engine's hello list this word.
const FeatureOrgAccessExact = "org_access_exact"

// FeatureOrgSharesExpect says PUT /v1/workstreams/{id}/shares
// ([WorkstreamSharesPut]) and PUT /v1/canvases/{id}/shares
// ([CanvasSharesPut]) take Expect: [GrantExpect] entries, without Share,
// checked in the same transaction as the route's whole save (owner, shares,
// private, the linked workstreams). One that no longer holds is answered 412
// and nothing is saved. A hand-over that replaces someone's legacy share with
// a grant is written this way, held to that exact grant. An older server
// refuses expect on a workstream (422) and drops it on a canvas, and an older
// engine drops it on both: a client sends it only where both the server's
// /v1/features and the engine's hello list this word, and checks that before
// any write of the change it belongs to.
const FeatureOrgSharesExpect = "org_shares_expect"

// FeatureOrgAccessBatchLarge says the batch's lists that name rows the item
// already holds are not capped at [AccessBatchMost]: Remove, and each
// GrantExpect's Grants. Each id in one of them must be a distinct live stored
// grant on the item (a duplicate is 422, a missing or lapsed one 412), so a
// valid list is never longer than the rows the item holds. Add, Shares and
// the number of Expect entries stay at [AccessBatchMost]. The engine relays
// up to [AccessBatchRowsMost] ids in each of those lists.
const FeatureOrgAccessBatchLarge = "org_access_batch_large"

// AccessBatchMost is the most entries a batch's Add, Shares and Expect each
// carry, and a shares route's Expect; without [FeatureOrgAccessBatchLarge],
// Remove and each Expect's Grants too.
const AccessBatchMost = 100

// AccessBatchRowsMost is the most grant ids the engine relays in a batch's
// Remove, and in each GrantExpect's Grants, with [FeatureOrgAccessBatchLarge].
const AccessBatchRowsMost = 5000

// GrantExpect is what one subject must still hold on the item for a batch to
// be written: each stored grant named in Grants, live, and, when Share is set,
// exactly that legacy share role ("" for none). Without Exact, rows added since
// do not matter. With Exact, Grants is the subject's whole set of live stored
// grants on the item: one given since refuses the batch too, so a batch that
// counts a grant someone else gave as already standing for what it would put
// back is written only while that grant stands and nothing else arrived. Share
// is checked on a workstream and, with [FeatureOrgAccessExact], on a canvas.
type GrantExpect struct {
	Subject AccessSubject `json:"subject"`
	Grants  []string      `json:"grants,omitempty"`
	Exact   bool          `json:"exact,omitempty"`
	Share   *string       `json:"share,omitempty"`
}

// ShareSet sets one subject's legacy share on a workstream, or with
// [FeatureOrgAccessExact] on a canvas, to Role, or takes it out when Role is
// "". Nobody else's share moves. Each is allowed as the item's own shares
// route allows it, and written in the batch's transaction.
type ShareSet struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Role string `json:"role"`
}

// GrantBatch is the body of POST /v1/resources/{kind}/{id}/grants/batch.
type GrantBatch struct {
	Expect []GrantExpect `json:"expect,omitempty"`
	Add    []GrantNew    `json:"add,omitempty"`
	Remove []string      `json:"remove,omitempty"`
	Shares []ShareSet    `json:"shares,omitempty"`
}

// GrantBatchDone answers a batch: the grants it stored, with their ids, and
// the ids it removed.
type GrantBatchDone struct {
	Added   []AccessGrant `json:"added"`
	Removed []string      `json:"removed"`
}

type GrantPreview struct {
	Gains          []string       `json:"gains"`
	Loses          []string       `json:"loses"`
	AudienceBefore AccessAudience `json:"audience_before"`
	AudienceAfter  AccessAudience `json:"audience_after"`
}

// The live events a change of access sends: who may see a resource of a kind
// without its own events (a chat, a file, an agent) changed, or the
// organization's access policy did.
const (
	EventResourceChanged  = "resource.changed"
	EventOrgPolicyChanged = "org.policy_changed"
)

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

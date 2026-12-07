package api

// OrgChatSearch is GET /v1/searchref/workstreams/{id}/messages?q=: the
// caller's own chats in that project and the chats others shared with them
// there whose words match, newest chat first. No other chat is read. Truncated says more matched than were kept.
type OrgChatSearch struct {
	Hits      []OrgChatHit `json:"hits"`
	Truncated bool         `json:"truncated,omitempty"`
}

// OrgChatHit is one matching message: the chat, its title, the message's seq
// (the anchor GET /v1/searchref/workstreams/{id}/agent?chat=&seq= opens), who
// said it, when, and an excerpt around the match.
type OrgChatHit struct {
	Chat string `json:"chat"`
	// Owner is the chat's owner when it is another person's chat shared with
	// the caller; absent for the caller's own.
	Owner   string `json:"owner,omitempty"`
	Title   string `json:"title,omitempty"`
	Seq     int    `json:"seq"`
	Kind    string `json:"kind"`
	By      string `json:"by,omitempty"`
	At      string `json:"at"`
	Excerpt string `json:"excerpt"`
}

// OrgChatWindow is GET /v1/searchref/workstreams/{id}/messages/around?chat=&seq=&owner=:
// the person and agent lines around one search hit (up to two before, the hit,
// one after), read under the same rules OrgChatSearch reads under. Owner names
// a chat another person shared with the caller; absent is the caller's own.
type OrgChatWindow struct {
	Lines []OrgChatLine `json:"lines"`
}

// OrgChatLine is one line of a window: its seq, who said it, when, and its
// words (clipped to about a preview's length).
type OrgChatLine struct {
	Seq  int    `json:"seq"`
	Kind string `json:"kind"`
	By   string `json:"by,omitempty"`
	At   string `json:"at"`
	Text string `json:"text"`
}

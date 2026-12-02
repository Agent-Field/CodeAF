package api

// OrgChatSearch is GET /v1/searchref/workstreams/{id}/messages?q=: the
// caller's OWN chats in that project whose words match, newest chat first.
// Nobody else's chat is read. Truncated says more matched than were kept.
type OrgChatSearch struct {
	Hits      []OrgChatHit `json:"hits"`
	Truncated bool         `json:"truncated,omitempty"`
}

// OrgChatHit is one matching message: the chat, its title, the message's seq
// (the anchor GET /v1/searchref/workstreams/{id}/agent?chat=&seq= opens), who
// said it, when, and an excerpt around the match.
type OrgChatHit struct {
	Chat    string `json:"chat"`
	Title   string `json:"title,omitempty"`
	Seq     int    `json:"seq"`
	Kind    string `json:"kind"`
	By      string `json:"by,omitempty"`
	At      string `json:"at"`
	Excerpt string `json:"excerpt"`
}

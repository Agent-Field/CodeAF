package factory

import "time"

// OrgMessageSend carries person IDs explicitly from the composer's typed references.
type OrgMessageSend struct {
	Text     string   `json:"text"`
	Mentions []string `json:"mentions,omitempty"`
}

type OrgDirectMessage struct {
	ID              string    `json:"id"`
	Sender          string    `json:"sender"`
	Recipient       string    `json:"recipient"`
	Text            string    `json:"text"`
	Mentions        []string  `json:"mentions,omitempty"`
	SentAt          time.Time `json:"sent_at"`
	Revision        int       `json:"revision"`
	UnfurlDismissed bool      `json:"unfurl_dismissed,omitempty"`
}

type OrgDirectThread struct {
	Peer       string             `json:"peer"`
	Revision   int                `json:"revision"`
	Messages   []OrgDirectMessage `json:"messages"`
	NextCursor int                `json:"next_cursor,omitempty"`
}

type OrgMessageSent struct {
	Revision int              `json:"revision"`
	Message  OrgDirectMessage `json:"message"`
}

type OrgMentionNotification struct {
	Cursor    int    `json:"cursor"`
	MessageID string `json:"message_id"`
	Sender    string `json:"sender"`
}

type OrgMentionInbox struct {
	Notifications []OrgMentionNotification `json:"notifications"`
	NextCursor    int                      `json:"next_cursor,omitempty"`
}

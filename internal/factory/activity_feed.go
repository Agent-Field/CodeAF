package factory

// ActivityNotice is a person's durable notification and the source it opens.
type ActivityNotice struct {
	ID      string         `json:"id"`
	At      int64          `json:"at"`
	Title   string         `json:"title"`
	Source  string         `json:"source"`
	Preview string         `json:"preview,omitempty"`
	Target  ActivityTarget `json:"target"`
	Read    bool           `json:"read"`
	// Pub is the row's own id in its reader's history: random, meaningless
	// and never what the notice is about. It is never sent as itself: a
	// notice whose source its reader may no longer open is sent under it in
	// place of ID, which names that source. A cursor or a read mark may name
	// a row by either.
	Pub string `json:"-"`
}

type ActivityTarget struct {
	Kind   string `json:"kind"`
	WS     string `json:"ws,omitempty"`
	Object string `json:"object"`
	Sub    string `json:"sub,omitempty"`
}

type ActivityFeed struct {
	Notices []ActivityNotice `json:"notices"`
	More    bool             `json:"more"`
}

type ActivityUpdate struct {
	Notices []ActivityNotice `json:"notices,omitempty"`
	Read    string           `json:"read,omitempty"`
}

// TaskAssignedNotice is what a person's "Task assigned to you" notice for t
// is made of, the same wherever it is written: when the task was made, by
// the history's read that walks the reader's work, both from the task alone.
// key is its part of the notice id and names ONE HAND-OFF: who handed it,
// to whom, and when (HandedAt), so the same person handing it to the same
// owner again is a new notice and an edit that hands nothing is the same
// one. A hand kept before HandedAt was recorded keeps the id it always had,
// so a notice already read stays read. A task its owner was given when it
// was made is that one making. ok is false when nobody else gave it to them.
func TaskAssignedNotice(t WorkstreamTask) (key string, by PersonRef, at string, ok bool) {
	if t.Owner.Kind != TaskOwnerPerson || t.Owner.ID == "" {
		return "", PersonRef{}, "", false
	}
	switch {
	case t.HandedBy != nil && t.HandedBy.ID != t.Owner.ID:
		key, at = "assigned/"+t.HandedBy.ID+"/"+t.Owner.ID, t.UpdatedAt
		if t.HandedAt != "" {
			key, at = key+"/"+t.HandedAt, t.HandedAt
		}
		return key, *t.HandedBy, at, true
	case t.CreatedBy.ID != "" && t.CreatedBy.ID != t.Owner.ID:
		return "assigned/" + t.CreatedBy.ID + "/" + t.Owner.ID, t.CreatedBy, t.CreatedAt, true
	}
	return "", PersonRef{}, "", false
}

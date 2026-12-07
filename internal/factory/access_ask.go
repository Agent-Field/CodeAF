package factory

import "time"

// AccessAsk is a person's ask for access to an item they hold a reference to
// but may not read (a sealed reference). It names the item by kind and id
// only, which the asker already held; only someone who may share the item
// reads its title and decides, through the grants route.
type AccessAsk struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Resource string    `json:"resource"`
	By       string    `json:"by"`
	Note     string    `json:"note,omitempty"`
	At       time.Time `json:"at"`
}

// AccessAsks is every open ask, by id.
type AccessAsks map[string]AccessAsk

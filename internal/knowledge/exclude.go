package knowledge

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
)

// exclusionsKey keeps the chats a person has told learning never to read.
const exclusionsKey = "exclusions"

// ExcludedMost bounds how many chats a person may exclude.
const ExcludedMost = 2000

// Excluded is the chats learning will not read, sorted.
func (v *Vault) Excluded() ([]string, error) {
	doc, err := v.state(exclusionsKey)
	if err != nil {
		return nil, err
	}
	out := stringsValue(doc["chats"])
	slices.Sort(out)
	return out, nil
}

// SetExcluded tells learning to stop (on) or resume (off) reading one chat.
// It holds from the next pass on; what learning already wrote from the chat
// stays until the person removes it, and the answer says nothing else.
func (v *Vault) SetExcluded(chat string, on bool) ([]string, error) {
	chat = strings.TrimSpace(chat)
	if chat == "" || len(chat) > 256 {
		return nil, fmt.Errorf("%w: choose a chat", ErrInvalidLibraryChange)
	}
	var out []string
	err := v.writeLibrary(func(tx *sql.Tx) error {
		doc, err := stateDocument(tx, exclusionsKey)
		if err != nil {
			return err
		}
		chats := stringsValue(doc["chats"])
		at := slices.Index(chats, chat)
		switch {
		case on && at < 0:
			if len(chats) >= ExcludedMost {
				return fmt.Errorf("%w: at most %d chats can be excluded", ErrInvalidLibraryChange, ExcludedMost)
			}
			chats = append(chats, chat)
		case !on && at >= 0:
			chats = slices.Delete(chats, at, at+1)
		}
		slices.Sort(chats)
		out = chats
		return saveState(tx, exclusionsKey, document{"chats": chats})
	})
	return out, err
}

// excludedHistory is history less the chats the person excluded: learning
// never lists, and so never reads, them.
type excludedHistory struct {
	History
	chats map[string]bool
}

func (h excludedHistory) Inventory(ctx context.Context) ([]Journal, error) {
	all, err := h.History.Inventory(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(j Journal) bool { return h.chats[j.Session] || h.chats[j.ID] }), nil
}

// withoutExcluded wraps history so a pass skips every excluded chat.
func (v *Vault) withoutExcluded(history History) History {
	chats, err := v.Excluded()
	if err != nil || len(chats) == 0 {
		return history
	}
	set := make(map[string]bool, len(chats))
	for _, c := range chats {
		set[c] = true
	}
	return excludedHistory{History: history, chats: set}
}

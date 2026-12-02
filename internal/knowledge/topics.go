package knowledge

import (
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"
)

type TopicMove struct {
	ID       string `json:"id"`
	Revision string `json:"revision"`
	Topic    string `json:"topic"`
}

type TopicRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type TopicUpdate struct {
	Collection string       `json:"collection"`
	Revision   string       `json:"revision"`
	Rename     *TopicRename `json:"rename,omitempty"`
	Moves      []TopicMove  `json:"moves,omitempty"`
}

func pageCollection(p Page) string {
	if p.Collection != "" {
		return p.Collection
	}
	if len(p.Folder) > 0 && p.Folder[0] != "" {
		return collectionID(p.Folder[0])
	}
	return ""
}

func (v *Vault) UpdateTopics(update TopicUpdate) (string, error) {
	if update.Rename == nil && len(update.Moves) == 0 {
		return "", fmt.Errorf("%w: choose a topic or page to move", ErrInvalidLibraryChange)
	}
	var revision string
	err := v.writeLibrary(func(tx *sql.Tx) error {
		current, err := stateDocument(tx, "revision")
		if err != nil {
			return err
		}
		if update.Revision == "" || textValue(current["value"]) != update.Revision {
			return ErrPageChanged
		}
		pages, err := readPages(tx)
		if err != nil {
			return err
		}
		byID := make(map[string]Page)
		for _, p := range pages {
			if pageCollection(p) == update.Collection && update.Collection != "" {
				byID[p.ID] = p
			}
		}
		memberships := map[string]string{}
		if r := update.Rename; r != nil {
			from, to := strings.TrimSpace(r.From), strings.TrimSpace(r.To)
			if !validTitle(from) || !validTitle(to) {
				return ErrInvalidTitle
			}
			for _, p := range byID {
				if len(p.Folder) > 1 && p.Folder[1] == from {
					memberships[p.ID] = to
				}
			}
			if len(memberships) == 0 {
				return os.ErrNotExist
			}
		}
		seen := map[string]bool{}
		for _, move := range update.Moves {
			p, ok := byID[move.ID]
			if !ok {
				return os.ErrNotExist
			}
			if move.Revision == "" || move.Revision != p.Revision {
				return ErrPageChanged
			}
			topic := strings.TrimSpace(move.Topic)
			if seen[p.ID] || (topic != "" && !validTitle(topic)) {
				return fmt.Errorf("%w: choose a single topic for each page", ErrInvalidLibraryChange)
			}
			seen[p.ID] = true
			memberships[p.ID] = topic
		}
		overrides, err := readOverrides(tx)
		if err != nil {
			return err
		}
		for id, topic := range memberships {
			next := overrides[id]
			if next.ID == "" {
				next = pageOverride{ID: id, ChoicesOnly: true}
			}
			next.Topic = &topic
			if err = writeOverride(tx, next); err != nil {
				return err
			}
			overrides[id] = next
		}
		if err = republishPages(tx, overrides); err != nil {
			return err
		}
		edits, err := stateDocument(tx, topicEditsKey)
		if err != nil {
			return err
		}
		edits[update.Collection] = time.Now().UTC().Format(time.RFC3339Nano)
		if err = saveState(tx, topicEditsKey, edits); err != nil {
			return err
		}
		current, err = stateDocument(tx, "revision")
		revision = textValue(current["value"])
		return err
	})
	return revision, err
}

func applyTopicChange(folder []string, topic *string) []string {
	if topic == nil || len(folder) == 0 {
		return folder
	}
	changed := []string{folder[0]}
	if *topic != "" {
		changed = append(changed, *topic)
		if len(folder) > 2 {
			changed = append(changed, folder[2:]...)
		}
	}
	return changed
}

// topicEditsKey keeps, per collection, when its topic map was last edited.
const topicEditsKey = "topic_edits"

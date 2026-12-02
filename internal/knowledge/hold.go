package knowledge

import (
	"database/sql"
	"slices"
)

// holdKey keeps the Library's "Changes wait for review" setting: whether a
// page learning writes from chats waits for the person's Accept before it
// appears in search, links and answers.
const holdKey = "hold_learned"

// holdRule is the setting as publication applies it. Known names the pages
// already in the Library when the hold was switched on; they stay published,
// so turning the hold on never hides a Library the person already reads.
type holdRule struct {
	On    bool
	Known map[string]bool
}

func readHold(db stateReader) (holdRule, error) {
	doc, err := stateDocument(db, holdKey)
	if err != nil {
		return holdRule{}, err
	}
	rule := holdRule{On: flag(doc["on"]), Known: map[string]bool{}}
	for _, id := range stringsValue(doc["known"]) {
		rule.Known[id] = true
	}
	return rule, nil
}

// held says whether a learned page waits for review. Only a subject page
// that learning wrote from chats, that no person has edited and that has
// never been accepted waits. A page already accepted keeps appearing when
// learning later changes it; that later change is review_pending, as before.
func (r holdRule) held(p Page) bool {
	if !r.On || r.Known[p.ID] || p.Draft || p.HumanEdited || (p.Kind != "" && p.Kind != "subject") || !LearnedFromChats(p) {
		return false
	}
	return p.Review == nil || p.Review.Decision != ReviewAccepted
}

// HoldLearned reads the "Changes wait for review" setting.
func (v *Vault) HoldLearned() (bool, error) {
	doc, err := v.state(holdKey)
	if err != nil {
		return false, err
	}
	return flag(doc["on"]), nil
}

// SetHoldLearned switches the hold and republishes the Library under it in
// the same write. Switching it on records the pages already published, which
// stay; switching it off releases every held page.
func (v *Vault) SetHoldLearned(on bool) (bool, error) {
	err := v.writeLibrary(func(tx *sql.Tx) error {
		prior, err := readHold(tx)
		if err != nil {
			return err
		}
		known := []string{}
		if on {
			if prior.On {
				for id := range prior.Known {
					known = append(known, id)
				}
			} else {
				pages, err := readPages(tx)
				if err != nil {
					return err
				}
				for _, p := range pages {
					if !p.Held {
						known = append(known, p.ID)
					}
				}
			}
		}
		slices.Sort(known)
		if err = saveState(tx, holdKey, document{"on": on, "known": known}); err != nil {
			return err
		}
		overrides, err := readOverrides(tx)
		if err != nil {
			return err
		}
		return republishPages(tx, overrides)
	})
	return on, err
}

// withoutHeld removes held pages and the claims only they carry from a
// publication, so an answer never cites a page the person has not accepted.
func withoutHeld(vault document, pages []Page) document {
	held := map[string]bool{}
	for _, p := range pages {
		if p.Held {
			held[p.ID] = true
		}
	}
	if len(held) == 0 {
		return vault
	}
	kept := []document{}
	shown := map[string]bool{}
	hidden := map[string]bool{}
	for _, n := range items(vault["notes"]) {
		if held[textValue(n["id"])] {
			for _, id := range stringsValue(n["claims"]) {
				hidden[id] = true
			}
			continue
		}
		for _, id := range stringsValue(n["claims"]) {
			shown[id] = true
		}
		kept = append(kept, n)
	}
	claims := []document{}
	for _, c := range items(vault["claims"]) {
		id := textValue(c["id"])
		if hidden[id] && !shown[id] {
			continue
		}
		claims = append(claims, c)
	}
	out := merge(vault, nil)
	out["notes"] = kept
	out["claims"] = claims
	return out
}

package knowledge

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Resolution is a human choice kept with its edit, so the accounts remain
// explainable after the compiler publishes another version of the guide.
type Resolution struct {
	Claims     []string `json:"claims"`
	Conflict   string   `json:"conflict"`
	Keep       string   `json:"keep"`
	KeepClaims []string `json:"keep_claims,omitempty"`
	Chosen     string   `json:"chosen"`
	Replaced   []string `json:"replaced"`
	Note       string   `json:"note,omitempty"`
	At         string   `json:"at"`
}

func (r Resolution) kept() []string {
	if len(r.KeepClaims) > 0 {
		return r.KeepClaims
	}
	return []string{r.Keep}
}

func (r Resolution) available(claims map[string]document) bool {
	for _, id := range r.kept() {
		if claims[id] == nil {
			return false
		}
	}
	return true
}

func (v *Vault) SettlePage(id, revision, conflict, keep, note string) error {
	_, err := v.SettlePageClaims(id, revision, conflict, []string{keep}, note)
	return err
}

func (v *Vault) SettlePageClaims(id, revision, conflict string, keep []string, note string) (Page, error) {
	if revision == "" {
		return Page{}, ErrPageChanged
	}
	if len(keep) == 0 || len(note) > 16000 {
		return Page{}, fmt.Errorf("%w: choose accounts from the current disagreement", ErrInvalidLibraryChange)
	}
	return v.changeLibraryPage(id, revision, func(tx *sql.Tx, p Page, prior pageOverride) (pageOverride, error) {
		var selected *Conflict
		for i := range p.Conflicts {
			c := &p.Conflicts[i]
			if ConflictID(*c) == conflict && c.State == "unresolved" {
				selected = c
				break
			}
		}
		if selected == nil {
			return prior, fmt.Errorf("%w: choose a current disagreement", ErrInvalidLibraryChange)
		}
		if len(sortedUnique(keep)) != len(keep) {
			return prior, fmt.Errorf("%w: choose distinct accounts", ErrInvalidLibraryChange)
		}
		published, err := stateDocument(tx, "published")
		if err != nil {
			return prior, err
		}
		claims := index(items(published["claims"]))
		chosen := []string{}
		for _, id := range keep {
			if !contains(selected.Claims, id) || claims[id] == nil {
				return prior, fmt.Errorf("%w: selected account is unavailable", ErrInvalidLibraryChange)
			}
			chosen = append(chosen, textValue(claims[id]["text"]))
		}
		r := Resolution{Claims: selected.Claims, Conflict: conflict, Chosen: strings.Join(chosen, "\n\n"), Replaced: []string{}, Note: note, At: time.Now().UTC().Format(time.RFC3339Nano)}
		if len(keep) == 1 {
			r.Keep = keep[0]
		} else {
			r.KeepClaims = keep
		}
		for _, id := range selected.Claims {
			if !contains(keep, id) {
				r.Replaced = append(r.Replaced, textValue(claims[id]["text"]))
			}
		}
		if prior.ID == "" {
			prior = pageOverride{ChoicesOnly: true}
		}
		prior.Resolutions = append(p.Resolutions, r)
		return prior, nil
	})
}

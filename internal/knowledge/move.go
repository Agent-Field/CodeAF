package knowledge

import (
	"database/sql"
	"fmt"
	"os"
)

// PageMove names the collection a page goes to, at the revision the caller
// read: the same page keeps its id, words, history and published state.
type PageMove struct {
	ID         string `json:"id"`
	Revision   string `json:"revision"`
	Collection string `json:"collection"`
}

// MovePage puts a page in another collection. The page keeps its id, its
// words, its history and its published state; only its place changes. A page
// the Library learned is moved by the map, not turned into a human edit:
// learning's article is left as it was written, and the page is not listed
// twice.
func (v *Vault) MovePage(id, expectedRevision, collection string) (Page, error) {
	if expectedRevision == "" {
		return Page{}, ErrPageChanged
	}
	return v.changeLibraryPage(id, expectedRevision, func(tx *sql.Tx, page Page, change pageOverride) (pageOverride, error) {
		pages, err := readPages(tx)
		if err != nil {
			return change, err
		}
		collections, err := readCollections(tx, pages)
		if err != nil {
			return change, err
		}
		var target *Collection
		for i := range collections {
			if collections[i].ID == collection {
				target = &collections[i]
				break
			}
		}
		if target == nil {
			return change, os.ErrNotExist
		}
		if pageCollection(page) == target.ID {
			return change, fmt.Errorf("%w: the page is already in that collection", ErrInvalidLibraryChange)
		}
		// A page learning wrote, untouched by a person, moves by its map: the
		// override must not read as a human edit with no body.
		if change.ManualCollection == "" && change.Markdown == "" {
			change.ChoicesOnly = true
		}
		change.ManualCollection, change.ManualFolder = target.ID, target.Title
		change.Topic = nil
		return change, nil
	})
}

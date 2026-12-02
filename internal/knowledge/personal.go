package knowledge

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

var ErrInvalidLibraryChange = errors.New("invalid Library change")

type Collection struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	ProjectID    string `json:"project_id,omitempty"`
	ProjectSpace string `json:"project_space,omitempty"`
	// MapEditedAt is when a person last renamed a topic or moved a page
	// between topics in this collection (knowledge.topics.update); absent
	// until the first such edit. Hello feature knowledge.map_edited_at.
	MapEditedAt string `json:"map_edited_at,omitempty"`
}

type PageCreate struct {
	Collection string `json:"collection"`
	Title      string `json:"title"`
	Markdown   string `json:"markdown,omitempty"`
	Draft      bool   `json:"draft,omitempty"`
}

func validTitle(title string) bool {
	return title != "" && len([]rune(title)) <= MaxTitleRunes &&
		strings.IndexFunc(title, unicode.IsControl) < 0 && !strings.ContainsAny(title, "\u2028\u2029")
}

func (v *Vault) CreateCollection(title string) (Collection, error) {
	title = strings.TrimSpace(title)
	if !validTitle(title) {
		return Collection{}, ErrInvalidTitle
	}
	legacyID := collectionID(title)
	c := Collection{ID: "manual:" + legacyID, Title: title}
	err := v.writeLibrary(func(tx *sql.Tx) error {
		// Keep the ID of any collection explicitly created by an older engine.
		var existing bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM collections WHERE id=?)", legacyID).Scan(&existing); err != nil {
			return err
		}
		if existing {
			c.ID = legacyID
		}
		_, err := tx.Exec("INSERT INTO collections(id,title) VALUES(?,?) ON CONFLICT(id) DO NOTHING", c.ID, c.Title)
		if err != nil {
			return err
		}
		if err = tx.QueryRow("SELECT title FROM collections WHERE id=?", c.ID).Scan(&c.Title); err != nil {
			return err
		}
		return saveLibraryRevision(tx)
	})
	return c, err
}

func collectionID(title string) string { return "collection:" + identity(foldText(title)) }

type libraryReader interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func readCollections(db libraryReader, pages []Page) ([]Collection, error) {
	projects, err := stateDocument(db, collectionProjectsKey)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT id,title FROM collections ORDER BY title,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[string]Collection{}
	for _, p := range pages {
		if p.Kind != "subject" {
			continue
		}
		if id := pageCollection(p); id != "" && len(p.Folder) > 0 {
			if _, ok := byID[id]; !ok {
				project, dedicated := strings.CutPrefix(id, projectCollectionPrefix)
				if !dedicated {
					project = textValue(projects[id])
				}
				collection := Collection{ID: id, Title: p.Folder[0], ProjectID: project}
				if collection.ProjectID != "" {
					collection.ProjectSpace = "personal"
				}
				byID[id] = collection
			}
		}
	}
	for rows.Next() {
		var c Collection
		if err := rows.Scan(&c.ID, &c.Title); err != nil {
			return nil, err
		}
		byID[c.ID] = c
	}
	edits, err := stateDocument(db, topicEditsKey)
	if err != nil {
		return nil, err
	}
	out := make([]Collection, 0, len(byID))
	for _, c := range byID {
		c.MapEditedAt = textValue(edits[c.ID])
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Title == out[j].Title {
			return out[i].ID < out[j].ID
		}
		return out[i].Title < out[j].Title
	})
	return out, rows.Err()
}

func (v *Vault) CreatePage(p PageCreate) (Page, error) {
	if p.Collection == "" || len(p.Collection) > 256 {
		return Page{}, fmt.Errorf("%w: choose a collection", ErrInvalidLibraryChange)
	}
	p.Title = strings.TrimSpace(p.Title)
	if !validTitle(p.Title) {
		return Page{}, ErrInvalidTitle
	}
	if err := validatePageBody(p.Markdown, p.Draft); err != nil {
		return Page{}, err
	}
	id := "manual:" + uuid.NewString()
	return v.changeLibraryPage(id, "", func(tx *sql.Tx, _ Page, _ pageOverride) (pageOverride, error) {
		pages, err := readPages(tx)
		if err != nil {
			return pageOverride{}, err
		}
		collections, err := readCollections(tx, pages)
		if err != nil {
			return pageOverride{}, err
		}
		for _, c := range collections {
			if c.ID == p.Collection {
				return pageOverride{Title: p.Title, Markdown: p.Markdown, ManualCollection: c.ID, ManualFolder: c.Title, Draft: p.Draft}, nil
			}
		}
		return pageOverride{}, os.ErrNotExist
	})
}

func (v *Vault) PublishPage(id, revision string) (Page, error) {
	if revision == "" {
		return Page{}, ErrPageChanged
	}
	return v.changeLibraryPage(id, revision, func(_ *sql.Tx, page Page, change pageOverride) (pageOverride, error) {
		if !page.Draft {
			return change, fmt.Errorf("%w: choose a draft", ErrInvalidLibraryChange)
		}
		if err := validatePageBody(change.Markdown, false); err != nil {
			return change, err
		}
		change.Draft = false
		change.UpdatedAt = ""
		return change, nil
	})
}

func validatePageBody(body string, draft bool) error {
	if len(body) > 128*1024 || (!draft && strings.TrimSpace(body) == "") {
		return fmt.Errorf("%w: a published page needs a body of at most 128 KiB", ErrInvalidLibraryChange)
	}
	return nil
}

func (v *Vault) writeLibrary(fn func(*sql.Tx) error) error {
	db, err := v.database()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// changeLibraryPage checks and returns revisions in the same write transaction
// that publishes the edited page.
func (v *Vault) changeLibraryPage(id, revision string, change func(*sql.Tx, Page, pageOverride) (pageOverride, error)) (Page, error) {
	var updated Page
	err := v.writeLibrary(func(tx *sql.Tx) error {
		var page Page
		if revision != "" {
			var err error
			page, err = readPage(tx, id)
			if err != nil {
				return err
			}
			if page.Revision != revision {
				return ErrPageChanged
			}
		}
		overrides, err := readOverrides(tx)
		if err != nil {
			return err
		}
		next, err := change(tx, page, overrides[id])
		if err != nil {
			return err
		}
		next.ID = id
		if next.UpdatedAt == "" {
			next.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		}
		if err := writeOverride(tx, next); err != nil {
			return err
		}
		overrides[id] = next
		if err := republishPages(tx, overrides); err != nil {
			return err
		}
		if !next.Deleted {
			updated, err = readPage(tx, id)
		}
		return err
	})
	return updated, err
}

func readPage(db libraryReader, id string) (Page, error) {
	var p Page
	var raw string
	err := db.QueryRow("SELECT payload FROM pages WHERE id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, os.ErrNotExist
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(raw), &p)
	return p, err
}

func writeOverride(tx *sql.Tx, next pageOverride) error {
	payload, err := json.Marshal(next)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO overrides(id,payload) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload", next.ID, string(payload))
	return err
}

func publishPages(tx *sql.Tx, generated document, overrides map[string]pageOverride) error {
	effective := applyNativeOverrides(generated, overrides)
	linkCompilation(effective)
	pages, err := materializePages(effective)
	if err != nil {
		return err
	}
	for _, change := range overrides {
		if change.Draft && change.ManualCollection != "" && !change.Deleted {
			pages = append(pages, Page{ID: change.ID, Title: change.Title, Kind: "subject", Scope: change.ManualFolder, Folder: []string{change.ManualFolder}})
		}
	}
	hold, err := readHold(tx)
	if err != nil {
		return err
	}
	pages, err = applyPageOverrides(pages, overrides, hold)
	if err != nil {
		return err
	}
	if err = storePages(tx, pages); err != nil {
		return err
	}
	if err = writeCollectionProjects(tx, pages, effective); err != nil {
		return err
	}
	// Keep the existing revision and publication path for vaults that have
	// no human metadata. The compiler's idle cycle does not need to read back
	// its just-written article payload to compute a separate metadata hash.
	if len(overrides) == 0 && !hold.On {
		var hasCollections bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM collections)").Scan(&hasCollections); err != nil {
			return err
		}
		if !hasCollections {
			if err = saveState(tx, "revision", document{"value": identity(effective)}); err != nil {
				return err
			}
			return saveState(tx, "published", effective)
		}
	}
	if err = saveState(tx, "published", effective); err != nil {
		return err
	}
	return saveLibraryRevision(tx)
}

func saveLibraryRevision(tx *sql.Tx) error {
	var published, overrides, collections, hold string
	err := tx.QueryRow(`SELECT coalesce((SELECT payload FROM state WHERE key='published'),'{}'),
  (SELECT json_group_array(payload) FROM (SELECT payload FROM overrides ORDER BY id)),
  (SELECT json_group_array(json_array(id,title)) FROM (SELECT id,title FROM collections ORDER BY id)),
  coalesce((SELECT payload FROM state WHERE key='hold_learned'),'')`).Scan(&published, &overrides, &collections, &hold)
	if err != nil {
		return err
	}
	parts := []string{hash(published), hash(overrides), hash(collections)}
	if hold != "" {
		// A Library that never set the hold keeps its earlier revisions.
		parts = append(parts, hash(hold))
	}
	return saveState(tx, "revision", document{"value": identity(parts)})
}

func republishPages(tx *sql.Tx, overrides map[string]pageOverride) error {
	generated, err := stateDocument(tx, "generated")
	if err != nil {
		return err
	}
	return publishPages(tx, generated, overrides)
}

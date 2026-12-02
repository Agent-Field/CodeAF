package knowledge

import (
	"database/sql"
	"strings"
)

const projectCollectionsKey = "project_collection_ids"

// A kept file's address was recorded when it entered the Library. Older
// publications already carry that address in both the source ID and session.
func personalFileProject(sourceID, session string) string {
	rest, ok := strings.CutPrefix(sourceID, WorkstreamFileSourcePrefix)
	if !ok {
		return ""
	}
	path, hash, ok := strings.Cut(rest, "@")
	project, file, split := strings.Cut(path, "/")
	if !ok || hash == "" || !split || project == "" || file == "" ||
		strings.ContainsAny(project, ":/") || strings.Contains(file, "/") ||
		session != "workstream:"+project {
		return ""
	}
	return project
}

func sourceProject(id string, source document) string {
	locator := object(object(source["provenance"])["locator"])
	if textValue(locator["project_space"]) == "personal" {
		return textValue(locator["project_id"])
	}
	return personalFileProject(id, textValue(source["session"]))
}

// A guide belongs to a project only if every source behind it identifies
// that project. A map follows only when all guides in its old folder agree.
func assignProjectCollections(tx *sql.Tx, pages []Page, publication document) (bool, error) {
	rows, err := tx.Query("SELECT id FROM collections")
	if err != nil {
		return false, err
	}
	manual := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return false, err
		}
		manual[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}

	sources := object(publication["sources"])
	targets := make([]string, len(pages))
	folders := map[string]string{}
	for i, page := range pages {
		id := pageCollection(page)
		if page.Kind != "subject" || id == "" || manual[id] {
			continue
		}
		if page.Collection == "" && !strings.HasPrefix(page.ID, "manual:") {
			if project := guideProject(page, sources); project != "" {
				targets[i] = projectCollectionPrefix + project
			}
		}
		if first, seen := folders[id]; !seen || first == targets[i] {
			folders[id] = targets[i]
		} else {
			folders[id] = ""
		}
	}
	changed := false
	for i := range pages {
		page := &pages[i]
		target := targets[i]
		if page.Kind == "map" && page.Collection == "" {
			target = folders[pageCollection(*page)]
		}
		if target == "" {
			continue
		}
		page.Collection = target
		if err := setPageRevision(page); err != nil {
			return false, err
		}
		changed = true
	}
	if changed {
		edits, err := stateDocument(tx, topicEditsKey)
		if err != nil {
			return false, err
		}
		for old, target := range folders {
			if target == "" {
				continue
			}
			if at := textValue(edits[old]); at > textValue(edits[target]) {
				edits[target] = at
			}
		}
		if len(edits) > 0 {
			if err := saveState(tx, topicEditsKey, edits); err != nil {
				return false, err
			}
		}
	}
	return changed, nil
}

func guideProject(page Page, sources document) string {
	project := ""
	for _, evidence := range page.Evidence {
		found := sourceProject(evidence.Source, object(sources[evidence.Source]))
		if found == "" || len(found) > 128 || strings.ContainsAny(found, ":/") || (project != "" && project != found) {
			return ""
		}
		project = found
	}
	return project
}

// Re-key old publications once from saved provenance, without reading any
// conversation or calling a provider.
func backfillCollectionProjects(db *sql.DB) error {
	const needed = `SELECT EXISTS(SELECT 1 FROM state WHERE key='published')
		AND NOT EXISTS(SELECT 1 FROM state WHERE key=?)`
	var backfill bool
	if err := db.QueryRow(needed, projectCollectionsKey).Scan(&backfill); err != nil || !backfill {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tx.QueryRow(needed, projectCollectionsKey).Scan(&backfill); err != nil || !backfill {
		return err
	}
	publication, err := stateDocument(tx, "published")
	if err != nil {
		return err
	}
	pages, err := readPages(tx)
	if err != nil {
		return err
	}
	changed, err := assignProjectCollections(tx, pages, publication)
	if err != nil {
		return err
	}
	if changed {
		if err := storePages(tx, pages); err != nil {
			return err
		}
		revision, err := stateDocument(tx, "revision")
		if err != nil {
			return err
		}
		if err := saveState(tx, "revision", document{"value": identity([]string{textValue(revision["value"]), projectCollectionsKey})}); err != nil {
			return err
		}
	}
	if err := saveState(tx, projectCollectionsKey, true); err != nil {
		return err
	}
	return tx.Commit()
}

package knowledge

import (
	"database/sql"
	"strings"
)

const collectionProjectsKey = "collection_projects"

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

// A collection belongs to a project only if every source behind its guides
// identifies that same project. Maps summarize guides and do not own them.
func writeCollectionProjects(tx *sql.Tx, pages []Page, publication document) error {
	sources := object(publication["sources"])
	projects := map[string]string{}
	ambiguous := map[string]bool{}
	for _, page := range pages {
		id := pageCollection(page)
		if id == "" || page.Kind != "subject" || strings.HasPrefix(page.ID, "manual:") {
			continue
		}
		if len(page.Evidence) == 0 {
			ambiguous[id] = true
		}
		for _, evidence := range page.Evidence {
			project := sourceProject(evidence.Source, object(sources[evidence.Source]))
			if project == "" || (projects[id] != "" && projects[id] != project) {
				ambiguous[id] = true
				continue
			}
			projects[id] = project
		}
	}
	result := document{}
	for id, project := range projects {
		if !ambiguous[id] {
			result[id] = project
		}
	}
	return saveState(tx, collectionProjectsKey, result)
}

// Existing vaults predate the collection index. Backfill once from their
// saved publication, under the same write lock that protects publication.
func backfillCollectionProjects(db *sql.DB) error {
	const needed = `SELECT EXISTS(SELECT 1 FROM state WHERE key='published')
		AND NOT EXISTS(SELECT 1 FROM state WHERE key=?)`
	var backfill bool
	if err := db.QueryRow(needed, collectionProjectsKey).Scan(&backfill); err != nil || !backfill {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = tx.QueryRow(needed, collectionProjectsKey).Scan(&backfill); err != nil || !backfill {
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
	if err = writeCollectionProjects(tx, pages, publication); err != nil {
		return err
	}
	return tx.Commit()
}

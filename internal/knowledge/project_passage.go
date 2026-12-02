package knowledge

import (
	"database/sql"
	"strings"
)

const projectCollectionPrefix = "project:"

type projectPassage struct {
	Source
	ProjectID string `json:"project_id"`
}

func (p projectPassage) publicationSource() document {
	return document{
		"id": p.ID, "session": p.Session, "role": p.Role, "ts": p.TS, "text": p.Text,
		"provenance": document{
			"kind": "agent_synthesis", "content_hash": identity(p.Text),
			"recorded_at": p.TS, "valid_at": p.TS, "independently_verified": false,
			"locator": document{"session": p.Session, "message": p.ID, "project_id": p.ProjectID, "project_space": "personal"},
		},
	}
}

// KeepProjectPassage publishes exactly the words the person selected in a
// saved project reply. The passage never enters the automatic compiler's
// source queue. The desk resolves the collection's title from its project ID.
func (v *Vault) KeepProjectPassage(source Source, project, title string) error {
	if !strings.HasPrefix(source.ID, KeptPassagePrefix) || source.Role != "assistant" ||
		project == "" || len(project) > 128 || strings.ContainsAny(project, ":/") {
		return ErrInvalidLibraryChange
	}
	if err := validateCapture(source); err != nil {
		return err
	}
	if err := validatePageBody(source.Text, false); err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if !validTitle(title) {
		title = "Kept passage"
	}
	source.ID += ":" + project
	passage := &projectPassage{Source: source, ProjectID: project}
	_, err := v.changeLibraryPage("manual:"+source.ID, "", func(_ *sql.Tx, _ Page, prior pageOverride) (pageOverride, error) {
		if prior.ID != "" {
			return prior, nil
		}
		return pageOverride{
			Title: title, Markdown: source.Text, ManualCollection: projectCollectionPrefix + project,
			ManualFolder: "Project", KeptPassage: passage,
		}, nil
	})
	return err
}

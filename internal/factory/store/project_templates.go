package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

const projectTemplatesSchema = `
CREATE TABLE IF NOT EXISTS project_templates (
	space TEXT NOT NULL,
	id TEXT NOT NULL,
	rev INTEGER NOT NULL,
	doc TEXT NOT NULL,
	PRIMARY KEY(space, id)
);
`

var ErrProjectTemplateGone = errors.New("project template not found")
var ErrProjectTemplateStale = errors.New("the template or space changed; read it again")
var ErrProjectTemplatesFull = errors.New("this space has reached its project template limit")

// ProjectTemplates lists the current revisions in the requested space.
func (st *Store) ProjectTemplates(space string) ([]factory.ProjectTemplate, error) {
	out := []factory.ProjectTemplate{}
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return out, err
	}
	rows, err := db.Query(`SELECT doc FROM project_templates WHERE space = ? ORDER BY id`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var doc string
		var template factory.ProjectTemplate
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(doc), &template); err != nil {
			return nil, err
		}
		out = append(out, template)
	}
	return out, rows.Err()
}

func checkTemplateRevision(tx *sql.Tx, space, id string, expected int) error {
	var rev int
	err := tx.QueryRow(`SELECT rev FROM project_templates WHERE space = ? AND id = ?`, space, id).Scan(&rev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if rev != expected {
		return ErrProjectTemplateStale
	}
	return nil
}

func checkTemplateSpace(tx *sql.Tx, space string, spaceRev, policyRev int) error {
	var rev int
	if err := tx.QueryRow(`SELECT rev FROM workstreams WHERE id = ?`, space).Scan(&rev); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrProjectTemplateGone
		}
		return err
	}
	if rev != spaceRev {
		return ErrProjectTemplateStale
	}
	return checkPolicyRev(tx, policyRev)
}

// SaveProjectTemplate writes over the exact observed revision. A new ID uses
// expected zero.
func (st *Store) SaveProjectTemplate(t factory.ProjectTemplate, expected, spaceRev, policyRev int) (factory.ProjectTemplate, error) {
	t.Rev = expected + 1
	err := st.wsTx(func(tx *sql.Tx) error {
		if err := checkTemplateSpace(tx, t.Space, spaceRev, policyRev); err != nil {
			return err
		}
		if err := checkTemplateRevision(tx, t.Space, t.ID, expected); err != nil {
			return err
		}
		if expected == 0 {
			var count int
			if err := tx.QueryRow(`SELECT count(*) FROM project_templates WHERE space = ?`, t.Space).Scan(&count); err != nil {
				return err
			}
			if count >= 128 {
				return ErrProjectTemplatesFull
			}
		}
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO project_templates(space, id, rev, doc) VALUES(?, ?, ?, ?)
			ON CONFLICT(space, id) DO UPDATE SET rev = excluded.rev, doc = excluded.doc`, t.Space, t.ID, t.Rev, string(raw))
		return err
	})
	return t, err
}

// ApplyProjectTemplate creates the project and its orders in one revision-
// guarded transaction so a failed order cannot leave a partially applied shape.
func (st *Store) ApplyProjectTemplate(t factory.ProjectTemplate, spaceRev, policyRev int, project factory.OrgWorkstream, orders []factory.WorkstreamOrder, grant *acl.Grant) error {
	return st.wsTx(func(tx *sql.Tx) error {
		if err := checkTemplateSpace(tx, t.Space, spaceRev, policyRev); err != nil {
			return err
		}
		if err := checkTemplateRevision(tx, t.Space, t.ID, t.Rev); err != nil {
			return err
		}
		if grant != nil {
			if err := st.insertGrant(tx, grant); err != nil {
				return err
			}
		}
		if err := putWorkstream(tx, normalizeWorkstream(project)); err != nil {
			return err
		}
		writer := OrderWrite{tx: tx}
		for _, order := range orders {
			if err := writer.Put(order, 0); err != nil {
				return err
			}
		}
		return nil
	})
}

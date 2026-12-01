package store

import (
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ArchiveTurnProject checks dependencies inside the transaction that would
// archive the child. Its overview journal is held by the caller.
func (st *Store) ArchiveTurnProject(parent, id, page string, rev int, deadline time.Time, now func() time.Time,
	mayManage func(factory.OrgWorkstream) bool, apply bool) (factory.OrgWorkstream, factory.OrgWorkstream, error) {
	var before factory.OrgWorkstream
	saved, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		project, found := all[id]
		if !found || project.Parent != parent || !mayManage(project) {
			return nil, ErrFileGone
		}
		if project.Rev != rev || project.ArchivedAt != nil || len(project.Pages) != 1 ||
			project.Pages[0].ID != page || project.Pages[0].Rev != 1 {
			return nil, ErrTaskStale
		}
		stamp := now()
		if !stamp.Before(deadline) {
			return nil, ErrTurnDocumentExpired
		}
		if len(project.Jobs) != 0 {
			return nil, ErrTurnDocumentInUse
		}
		for _, other := range all {
			if other.Parent == id || slices.Contains(other.Links, id) {
				return nil, ErrTurnDocumentInUse
			}
		}
		tasks, err := st.WorkstreamTasks(id)
		if err != nil {
			return nil, err
		}
		orders, err := st.WorkstreamOrders(id)
		if err != nil {
			return nil, err
		}
		versions, err := st.PageVersions(id, page)
		if err != nil {
			return nil, err
		}
		if len(tasks) != 0 || len(orders) != 0 || len(versions) != 0 {
			return nil, ErrTurnDocumentInUse
		}
		if !apply {
			return nil, nil
		}
		before = project
		project.ArchivedAt, project.UpdatedAt = &stamp, stamp
		all[id] = project
		return []string{id}, nil
	})
	return before, saved[id], err
}

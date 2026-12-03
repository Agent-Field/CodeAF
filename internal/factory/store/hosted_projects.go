package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// A coding chat (a hosted session) can be filed under a project. Filing is a
// link and nothing else: the chat's own registry row keeps no parent, so its
// access, its shares and its sandbox stay its own. The links are kept here,
// apart from the registry, as chat id -> project (workstream) id.
const (
	hostedProjectsFile = "hosted-projects.json"
	hostedProjectsLock = "hosted-projects.lock"
)

// ErrHostedProjectsUnreadable keeps damaged file contents out of errors and logs.
var ErrHostedProjectsUnreadable = errors.New("the projects coding chats are filed in cannot be read")

// HostedProjects answers every filed coding chat with the project it is
// filed in. A store that never filed one answers an empty map.
func (st *Store) HostedProjects() (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(st.root, hostedProjectsFile))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Links map[string]string `json:"links"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil, ErrHostedProjectsUnreadable
	}
	if doc.Links == nil {
		doc.Links = map[string]string{}
	}
	return doc.Links, nil
}

// SetHostedProject files chat in project under a cross-process lock; an empty
// project takes it out of any project.
func (st *Store) SetHostedProject(chat, project string) error {
	return st.underLock(filepath.Join(st.root, hostedProjectsLock), func() error {
		links, err := st.HostedProjects()
		if err != nil {
			return err
		}
		if links[chat] == project {
			return nil
		}
		if project == "" {
			delete(links, chat)
		} else {
			links[chat] = project
		}
		raw, err := json.Marshal(struct {
			Links map[string]string `json:"links"`
		}{links})
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, hostedProjectsFile), append(raw, '\n'))
	})
}

package serve

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// askFilesRefused checks the files an Ask names, and the pictures its answers
// show, against the task's own workstream at the moment the Ask is raised:
// each must be a live file there, and a picture must be an uploaded image.
// Whoever raises the Ask (a person or an agent) can name only what is in the
// workstream, so the decider never gets a link to something they cannot open.
func (h *Handler) askFilesRefused(ws factory.OrgWorkstream, asks ...*factory.TaskAsk) error {
	var files map[string]factory.WorkstreamFile
	for _, ask := range asks {
		if ask == nil || !askNamesFiles(*ask) {
			continue
		}
		if files == nil {
			var err error
			if files, err = h.foldFiles(ws); err != nil {
				return err
			}
		}
		for _, id := range ask.Files {
			if f, ok := files[strings.TrimSpace(id)]; !ok || f.DeletedAt != nil {
				return factory.TaskInvalid("this workstream has no file " + id + " for the question to name")
			}
		}
		for _, o := range ask.Options {
			id := strings.TrimSpace(o.Picture)
			if id == "" {
				continue
			}
			f, ok := files[id]
			if !ok || f.DeletedAt != nil || !askPicture(f) {
				return factory.TaskInvalid("an answer's picture is an uploaded image in this workstream; " + id + " is not")
			}
		}
	}
	return nil
}

func askNamesFiles(ask factory.TaskAsk) bool {
	if len(ask.Files) > 0 {
		return true
	}
	for _, o := range ask.Options {
		if strings.TrimSpace(o.Picture) != "" {
			return true
		}
	}
	return false
}

func askPicture(f factory.WorkstreamFile) bool {
	return f.Kind == factory.FileUpload && f.Upload != nil && strings.HasPrefix(f.Upload.Mime, "image/")
}

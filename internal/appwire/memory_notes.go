package appwire

import "strings"

const FeatureManualMemoryNotes = "memory.manual_notes"

type manualMemoryEditor interface {
	EditMemoryNote(id, text string, rev int64) (int64, error)
	ForgetMemoryNote(id string, rev int64) error
}

type manualNoteTarget struct {
	ID  string `json:"id"`
	Rev int64  `json:"rev"`
}

func (p manualNoteTarget) check() error {
	if strings.TrimSpace(p.ID) == "" || p.Rev <= 0 {
		return Errorf(CodeBadParams, "id and the note revision are required")
	}
	return nil
}

func checkManualNoteText(text string) error {
	if strings.TrimSpace(text) == "" || len(text) > ActionTextMax || !noControl(text) {
		return Errorf(CodeBadParams, "memory needs text of at most %d bytes", ActionTextMax)
	}
	return nil
}

func withManualMemoryNotesFeature(h Hello, e Engine) Hello {
	if _, ok := e.(manualMemoryEditor); ok {
		return withFeature(h, FeatureManualMemoryNotes)
	}
	return h
}

func init() {
	methods["memory.note_edit"] = typed(func(e Engine, p struct {
		manualNoteTarget
		MemoryNoteParams
	}) (*manualNoteTarget, error) {
		editor, ok := e.(manualMemoryEditor)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve memory.note_edit")
		}
		if err := p.check(); err != nil {
			return nil, err
		}
		if err := checkManualNoteText(p.Text); err != nil {
			return nil, err
		}
		rev, err := editor.EditMemoryNote(p.ID, p.Text, p.Rev)
		if err != nil {
			return nil, err
		}
		return &manualNoteTarget{ID: p.ID, Rev: rev}, nil
	})
	methods["memory.note_forget"] = typed(func(e Engine, p manualNoteTarget) (*Empty, error) {
		editor, ok := e.(manualMemoryEditor)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve memory.note_forget")
		}
		if err := p.check(); err != nil {
			return nil, err
		}
		return done(editor.ForgetMemoryNote(p.ID, p.Rev))
	})
}

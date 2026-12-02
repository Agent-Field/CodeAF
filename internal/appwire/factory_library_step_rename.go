package appwire

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
)

// ── RENAMING A LIBRARY STEP, AS ITS OWN SAVE ────────────────────────────────
//
// factory.library_step_rename {factory, name, to, expect} gives one step of
// the factory's pipeline library a new name and saves the library, in one
// call: its definition (its words, who included, move with it) and every
// library pipeline that runs it. A step the library defines is renamed even
// when no pipeline of it runs the step yet.
//
// THE NEW NAME IS CHECKED AS EVERY NEW STEP NAME IS (pipeline.RenameLibraryStep,
// the rename_step checks): spelled as a step, a stage the runner can run, no
// step the library already has, and neither approve nor proof, from or into.
// The save is factory.library_set's: only the operator may write, and an
// expect.version that is not the kept version is [CodeStale] with nothing
// written. A job that already started keeps the stage names it started with.

// FeatureFactoryLibraryStepRename is announced when the engine serves
// factory.library_step_rename.
const FeatureFactoryLibraryStepRename = "factory.library_step_rename"

// FactoryLibraryStepRenameParams names the step, its new name and the
// library version the person read.
type FactoryLibraryStepRenameParams struct {
	Factory string                     `json:"factory"`
	Name    string                     `json:"name"`
	To      string                     `json:"to"`
	Expect  *FactoryPipelineCopyExpect `json:"expect"`
}

func withFactoryLibraryStepRenameFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryLibraryKeeper); ok {
		hello = withFeature(hello, FeatureFactoryLibraryStepRename)
	}
	return hello
}

func init() {
	const name = "factory.library_step_rename"
	methods[name] = shaped[FactoryLibraryStepRenameParams, FactoryLibrary](func(e Engine, raw json.RawMessage) (*FactoryLibrary, error) {
		k, err := libraryKeeper(e, name)
		if err != nil {
			return nil, err
		}
		var p FactoryLibraryStepRenameParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		if p.Factory, err = factoryID(strings.TrimSpace(p.Factory)); err != nil {
			return nil, err
		}
		p.Name, p.To = strings.TrimSpace(p.Name), strings.TrimSpace(p.To)
		if p.Name == "" || p.To == "" {
			return nil, Errorf(CodeBadParams, "name and to are required")
		}
		if p.Expect == nil || p.Expect.Version < 1 {
			return nil, Errorf(CodeBadParams, "expect.version is required: send the version of the library the person read")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		read, err := k.FactoryLibrary(ctx, p.Factory)
		if err != nil {
			return nil, err
		}
		if read.Version != p.Expect.Version {
			return nil, Errorf(CodeStale, "the library changed since it was read (version %d, read %d); read it again; nothing was saved", read.Version, p.Expect.Version)
		}
		ed, err := pipeline.RenameLibraryStep(read.Text, p.Name, p.To)
		if err != nil {
			var bad *pipeline.EditError
			if !errors.As(err, &bad) {
				return nil, Errorf(CodeEngine, "the step could not be renamed")
			}
			return nil, PipelineEditRefusal(p.Factory, "", bad)
		}
		text := ed.Text
		set, err := CheckLibrarySet(FactoryLibrarySetParams{Factory: p.Factory, Text: &text, Expect: p.Expect})
		if err != nil {
			return nil, err
		}
		out, err := k.FactoryLibrarySet(ctx, set)
		if err != nil {
			return nil, err
		}
		if out.Pipelines == nil {
			out.Pipelines = []FactoryLibraryChoice{}
		}
		return &out, nil
	})
}

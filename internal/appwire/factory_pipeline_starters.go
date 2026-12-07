package appwire

import "github.com/Agent-Field/codeaf/internal/factory/pipeline"

// ── PIPELINE STARTERS (EF3) ─────────────────────────────────────────────────
//
// factory.pipeline_starters answers the pipelines codeaf suggests for a
// factory's library (pipeline.Starters): {starters: [{name, title, about,
// steps[], edit}]}. edit is the add_pipeline edit factory.library_preview
// takes to add it; writing it stays factory.library_set, the operator's.
// It reads nothing and asks no one.

// FeatureFactoryPipelineStarters is the hello word.
const FeatureFactoryPipelineStarters = "factory.pipeline_starters"

// FactoryStarterPipeline is one suggested pipeline and the edit that adds it.
type FactoryStarterPipeline struct {
	pipeline.Starter
	Edit FactoryPipelineEdit `json:"edit"`
}

// FactoryPipelineStarters is factory.pipeline_starters' answer.
type FactoryPipelineStarters struct {
	Starters []FactoryStarterPipeline `json:"starters"`
}

func withFactoryPipelineStartersFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(FactoryLibraryKeeper); ok {
		hello = withFeature(hello, FeatureFactoryPipelineStarters)
	}
	return hello
}

func pipelineStarters() *FactoryPipelineStarters {
	out := &FactoryPipelineStarters{Starters: []FactoryStarterPipeline{}}
	for _, s := range pipeline.Starters() {
		out.Starters = append(out.Starters, FactoryStarterPipeline{Starter: s,
			Edit: FactoryPipelineEdit{Op: pipeline.OpAddPipeline, Name: s.Name, Steps: append([]string{}, s.Steps...)}})
	}
	return out
}

func init() {
	methods[FeatureFactoryPipelineStarters] = typed(func(e Engine, _ FactoryRef) (*FactoryPipelineStarters, error) {
		if _, ok := e.(FactoryLibraryKeeper); !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine keeps no pipeline library")
		}
		return pipelineStarters(), nil
	})
}

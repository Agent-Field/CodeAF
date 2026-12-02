package appwire

import (
	"slices"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
)

// FeatureFactoryLibrarySteps says factory.library answers carry steps[]:
// every step the library's pipelines run, with its role (kind, effort,
// approver) and whether the library wrote it or it ships with codeaf.
const FeatureFactoryLibrarySteps = "factory.library_steps"

// FeatureFactoryLibraryStepModel says factory.library steps[] carry model:
// the model id the library's pipeline file pins the step to.
const FeatureFactoryLibraryStepModel = "factory.library_step_model"

// FactoryLibraryStep is one step a library pipeline runs, as it runs there.
// Kind is the stage kind (chat, check, gate, post, agentfield); Effort the
// crew word whose model the step runs on ("" the knee); Who and Pass an
// approve step's approver words. From is library when the library writes the
// step's definition and built_in when it runs the shipped one. Model is the
// model id the library pins the step to (pipeline.Step.Model), absent when it
// pins none; a job may still pick another per step (factory.StepModel), and
// job reads carry what it ran on as steps[].runs_on.
type FactoryLibraryStep struct {
	Name      string   `json:"name"`
	Label     string   `json:"label,omitempty"`
	From      string   `json:"from" enum:"library,built_in"`
	Kind      string   `json:"kind"`
	Effort    string   `json:"effort,omitempty"`
	Who       string   `json:"who,omitempty"`
	Pass      string   `json:"pass,omitempty"`
	Max       int      `json:"max,omitempty"`
	Model     string   `json:"model,omitempty"`
	Pipelines []string `json:"pipelines"`
}

// LibrarySteps is every step the library's pipelines run, first use first,
// each once with the pipelines that run it. nil for an empty library or one
// that does not read.
func LibrarySteps(text string, choices []FactoryLibraryChoice) []FactoryLibraryStep {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	lib, err := pipeline.ParseLibrary(text)
	if err != nil {
		return nil
	}
	shipped := pipeline.Builtins()
	var out []FactoryLibraryStep
	at := map[string]int{}
	for _, c := range choices {
		for _, st := range lib.Named(c.Name) {
			if i, ok := at[st.Name]; ok {
				if !slices.Contains(out[i].Pipelines, c.Name) {
					out[i].Pipelines = append(out[i].Pipelines, c.Name)
				}
				continue
			}
			kind := string(st.Kind)
			if kind == "" {
				kind = string(factory.StageChat)
			}
			from := pipeline.FromBuiltIn
			if own, ok := lib.Steps[st.Name]; ok && !sameStep(own, shipped[st.Name]) {
				from = pipeline.FromLibrary
			} else if _, ok := shipped[st.Name]; !ok && !factory.IsApprove(st) {
				from = pipeline.FromLibrary
			}
			at[st.Name] = len(out)
			out = append(out, FactoryLibraryStep{Name: st.Name, Label: strings.TrimSpace(st.Label), From: from, Kind: kind,
				Effort: st.Effort, Who: st.Who, Pass: st.Pass, Max: st.Max, Model: st.PipelineModel, Pipelines: []string{c.Name}})
		}
	}
	return out
}

func sameStep(a, b pipeline.Step) bool {
	return a.Label == b.Label && a.Prompt == b.Prompt && a.Kind == b.Kind && a.When == b.When && a.Effort == b.Effort &&
		a.Fanout == b.Fanout && a.Until == b.Until && a.Max == b.Max && a.Who == b.Who && a.Pass == b.Pass && a.Model == b.Model && len(a.Input) == 0 && len(b.Input) == 0
}

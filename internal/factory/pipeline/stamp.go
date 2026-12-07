package pipeline

import (
	"reflect"
	"slices"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// StampSteps gives a job that has never run the steps f runs for its kind, so
// the pipeline a repository's file says now is the one a start runs, whichever
// door starts it: an issue is stamped with the default steps when it arrives,
// and the file may name others. Only a job still on those arrival steps is
// stamped. One that ran, one whose steps were changed for it
// ([factory.Item.Adapted]) and one made with steps of its own keep theirs. It
// reports whether it changed the steps. A run-as-new copy keeps its source's
// steps even when they happen to match the built-in defaults.
func StampSteps(it *factory.Item, f File) bool { return StampRecipe(it, f.Recipe()) }

// StampRecipe is [StampSteps] from a recipe already read: what a door that
// holds the job's recipe and not its file stamps with. THE STEP EDIT STAMPS
// FIRST, so a person who edits a step of a job that never ran edits the
// repository's steps: an edit to the arrival steps once made them the job's
// own, and the job then ran the built-in list with the edit, dropping the
// repository's pipeline it was meant to run.
func StampRecipe(it *factory.Item, recipe factory.Recipe) bool {
	if (it.SelectedPipeline != "" && it.SelectedPipeline != "default") || it.FromJob > 0 || it.Stream != nil || len(it.Adapted) > 0 || !sameSteps(it.Stages, factory.DefaultRecipe().For(it.Kind)) {
		return false
	}
	want := recipe.For(it.Kind)
	if len(want) == 0 || sameSteps(it.Stages, want) {
		return false
	}
	it.Stages = factory.CopyStages(want)
	it.SelectedPipeline = "default"
	return true
}

// StepsWouldChange says f would have replaced the steps of it had it been read
// when it started, for a read that came after its stream began.
func StepsWouldChange(it factory.Item, f File) bool {
	it.Stream = nil
	return StampSteps(&it, f)
}

// sameSteps compares two step lists as the store keeps them, where an empty
// proof list and a missing one are the same.
func sameSteps(a, b []factory.Stage) bool {
	return slices.EqualFunc(a, b, func(x, y factory.Stage) bool {
		px, py := x.Proof, y.Proof
		x.Proof, y.Proof = nil, nil
		return reflect.DeepEqual(x, y) && slices.Equal(px, py)
	})
}

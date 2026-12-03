package pipeline

import (
	"reflect"
	"testing"
)

// EVERY STARTER ADDS TO AN EMPTY LIBRARY AS IT STANDS: its name is not
// reserved, its steps are shipped, and the library it makes runs them in order.
func TestEveryStarterAddsToAnEmptyLibrary(t *testing.T) {
	for _, s := range Starters() {
		if why := ReservedPipeline(s.Name); why != "" {
			t.Fatalf("%s: %s", s.Name, why)
		}
		ed, err := LibraryEdited("", []EditOp{{Op: OpAddPipeline, Name: s.Name, Steps: s.Steps}})
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		lib := mustLibrary(t, ed.Text)
		got, ok := WithLibrary(Defaults(), lib).Resolve(s.Name)
		if !ok || got.From != FromLibrary || !reflect.DeepEqual(got.Steps, s.Steps) {
			t.Fatalf("%s resolves to %+v (%v)", s.Name, got, ok)
		}
	}
}

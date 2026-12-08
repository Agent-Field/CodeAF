package store

import (
	"reflect"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A COMMENT THE SERVER HANDED OVER IS HANDED OVER ONCE. TakeCanvasMarks
// answers only the marks nobody had been handed before, per canvas;
// ForgetCanvasMarks answers and drops the ones that had been; and a canvas
// that is removed takes its record with it.
func TestCanvasMarksAreHandedOverOnce(t *testing.T) {
	st := open(t)
	const one, other = "cv_abcdefghijkl", "cv_mnopqrstuvwx"
	take := func(canvas string, want []string, marks ...string) {
		t.Helper()
		got, err := st.TakeCanvasMarks(canvas, marks)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("taking %v of %s answered %v (%v), want %v", marks, canvas, got, err, want)
		}
	}
	take(one, []string{"m_a", "m_b"}, "m_a", "m_b")
	take(one, []string{"m_c"}, "m_b", "m_c", "m_a")
	take(one, nil, "m_a", "m_b", "m_c")
	// Another canvas has its own record.
	take(other, []string{"m_a"}, "m_a")

	handed, err := st.ForgetCanvasMarks(one, []string{"m_b", "m_never"})
	if err != nil || !reflect.DeepEqual(handed, []string{"m_b"}) {
		t.Fatalf("forgetting answered %v (%v), want the one that had been handed over", handed, err)
	}
	take(one, []string{"m_b"}, "m_a", "m_b")

	// Removing a canvas drops what was handed over on it, and nothing else.
	for _, id := range []string{one, other} {
		if _, err := st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
			all[id] = factory.OrgCanvas{ID: id, Owner: factory.WorkstreamOwner{Kind: "person", ID: "santosh"}}
			return true, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.EditCanvases(func(all factory.OrgCanvases) (bool, error) {
		delete(all, one)
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	take(one, []string{"m_a"}, "m_a")
	take(other, nil, "m_a")
}

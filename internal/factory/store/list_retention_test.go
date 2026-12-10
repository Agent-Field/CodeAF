package store

import (
	"fmt"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestListReadsRetentionOnceAndRefreshesIt(t *testing.T) {
	st := open(t)
	for range 8 {
		if _, err := st.Create(factory.Item{Title: "logged", Stream: &factory.Stream{Log: []factory.LogLine{{Text: "older"}, {Text: "newer"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	calls, limit := 0, 5
	st.SetOutputPolicy(func() (int, int) { calls++; return 1, limit })
	for _, list := range []struct {
		name string
		read func() ([]factory.Item, error)
	}{{"List", st.List}, {"ListSaved", st.ListSaved}, {"ListReadOnly", st.ListReadOnly}} {
		t.Run(list.name, func(t *testing.T) {
			for _, bytes := range []int{5, 10, 5} {
				calls, limit = 0, bytes
				items, err := list.read()
				if err != nil || len(items) != 8 {
					t.Fatalf("listing = %d items, %v", len(items), err)
				}
				if calls != 1 {
					t.Errorf("read retention %d times; want 1 for the entire listing", calls)
				}
				for _, it := range items {
					if len(it.Stream.Log) != bytes/5 || it.Stream.Log[len(it.Stream.Log)-1].Text != "newer" {
						t.Fatalf("retention %d: log = %+v", bytes, it.Stream.Log)
					}
				}
			}
		})
	}
}

func BenchmarkListLoggedFloor(b *testing.B) {
	st, err := Open(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	if _, err := st.ChangeRunnerSettings(func(*RunnerSettings) error { return nil }); err != nil {
		b.Fatal(err)
	}
	for i := range 200 {
		if _, err := st.Create(factory.Item{Title: fmt.Sprintf("job %d", i), Stream: &factory.Stream{Log: []factory.LogLine{{Text: "output"}}}}); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := st.List(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		items, err := st.List()
		if err != nil || len(items) != 200 {
			b.Fatalf("listing = %d, %v", len(items), err)
		}
	}
}

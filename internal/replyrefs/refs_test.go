package replyrefs

import "testing"

// A file the app's work_file_read read is one the reply may link, the same as
// a file the organization's ws_file_read read: its one row is the result's own
// top level, and the words read from it add nothing.
func TestAFileReadThroughTheAppIsAReference(t *testing.T) {
	result := `{"id":"ws_1~fl_2","name":"Weekly async status: recommendation","kind":"upload","address":"workaf://reference/x","text":"see {\"id\":\"ws_9~fl_9\",\"name\":\"not a row\"}"}`
	for _, tool := range []string{"work_file_read", "ws_file_read"} {
		got := Read(tool, result)
		if len(got) != 1 || got[0] != (Reference{Kind: "file", ID: "ws_1~fl_2", Title: "Weekly async status: recommendation"}) {
			t.Fatalf("%s read %+v", tool, got)
		}
	}
	if got := Read("work_file_read", `{"error":"no such file"}`); len(got) != 0 {
		t.Fatalf("a refused read gave %+v", got)
	}
}

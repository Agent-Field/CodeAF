package session

import (
	"encoding/json"
	"reflect"
	"testing"
	"unsafe"
)

// The extras moved behind one embedded pointer and the wire did not notice: a
// line written while RefKey, ThinkingMS and CompletionTasks were top-level
// fields decodes to the same facts, and an entry carrying them encodes them at
// the top level under the same names. An entry without them sends none.
func TestDisplayExtrasKeepTheWireShape(t *testing.T) {
	tags := []TaskReplyTag{{ID: 7, Title: "Repair export", State: "done"}}
	// What a peer from before the move sends: the three facts as top-level keys.
	legacy := map[string]any{"RefKey": "fp-1", "RunID": "run-1", "ThinkingMS": 14000, "Role": "assistant", "Text": "green", "CompletionTasks": tags}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	var got DisplayEntry
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.RefKey() != "fp-1" || got.ThinkingMS() != 14000 || !reflect.DeepEqual(got.CompletionTasks(), tags) || got.RunID != "run-1" || got.Text != "green" {
		t.Fatalf("legacy line decoded to %+v / %+v", got, got.DisplayExtras)
	}
	// What this build sends: the same keys at the top level, no nested object.
	again, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(again, &sent); err != nil {
		t.Fatal(err)
	}
	if _, nested := sent["DisplayExtras"]; nested {
		t.Fatalf("the extras went out nested: %s", again)
	}
	for key, want := range legacy {
		wantRaw, _ := json.Marshal(want)
		if string(sent[key]) != string(wantRaw) {
			t.Errorf("%s = %s, want %s", key, sent[key], wantRaw)
		}
	}
	// An entry with none sends none, and reads back as none.
	plain, _ := json.Marshal(DisplayEntry{Role: "user", Text: "hi"})
	var plainKeys map[string]json.RawMessage
	_ = json.Unmarshal(plain, &plainKeys)
	for _, key := range []string{"RefKey", "ThinkingMS", "CompletionTasks", "DisplayExtras"} {
		if _, present := plainKeys[key]; present {
			t.Errorf("an entry without extras sent %s: %s", key, plain)
		}
	}
	var back DisplayEntry
	if err := json.Unmarshal(plain, &back); err != nil || back.DisplayExtras != nil {
		t.Fatalf("a plain entry read back with extras %+v (%v)", back.DisplayExtras, err)
	}
	// The setters allocate only for a value that is set, and the entry stays in budget.
	var e DisplayEntry
	e.SetRefKey("")
	e.SetThinkingMS(0)
	e.SetCompletionTasks(nil)
	if e.DisplayExtras != nil {
		t.Fatal("zero setters allocated extras")
	}
	if size := unsafe.Sizeof(DisplayEntry{}); size > 328 {
		t.Fatalf("DisplayEntry is %d bytes", size)
	}
}

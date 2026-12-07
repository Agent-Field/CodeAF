package appwire

import (
	"encoding/json"
	"testing"
)

// A task read names the branch and commit its work was cut from, and an older
// row without them decodes as unknown rather than as an empty base.
func TestTaskCarriesBaseBranch(t *testing.T) {
	raw, _ := json.Marshal(Task{ID: "a/2", State: TaskFailed, Branch: "task/x", BaseBranch: "main", BaseCommit: "abc123"})
	var back Task
	if err := json.Unmarshal(raw, &back); err != nil || back.BaseBranch != "main" || back.BaseCommit != "abc123" {
		t.Fatalf("base did not survive the wire: %s (%v)", raw, err)
	}
	var old Task
	if err := json.Unmarshal([]byte(`{"id":"a/3","state":"failed"}`), &old); err != nil || old.BaseBranch != "" || old.BaseCommit != "" {
		t.Fatalf("an older row grew a base: %+v (%v)", old, err)
	}
}

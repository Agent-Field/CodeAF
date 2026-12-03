package appwire

import (
	"encoding/json"
	"testing"
)

// settings.set reads follow_focus as a switch and refuses anything else.
func TestSettingsPatchReadsFollowFocus(t *testing.T) {
	patch, err := decodeSettingsPatch(json.RawMessage(`{"follow_focus":false}`))
	if err != nil || patch.FollowFocus == nil || *patch.FollowFocus {
		t.Fatalf("patch = %+v (%v)", patch, err)
	}
	if _, err := decodeSettingsPatch(json.RawMessage(`{"follow_focus":"yes"}`)); codeOf(err) != CodeBadParams {
		t.Fatalf("a word passed as a switch: %v", err)
	}
}

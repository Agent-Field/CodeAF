package exec

import (
	"encoding/json"
	"strings"
	"testing"
)

// shTimeoutDescription reads the `t` property's description out of the schema
// the model is handed, from the same Definitions call the leaf sends.
func shTimeoutDescription(t *testing.T) string {
	t.Helper()
	for _, definition := range NewToolbox(workspace(t), "1", nil).Definitions() {
		if definition.Function.Name != "sh" {
			continue
		}
		properties, ok := definition.Function.Parameters["properties"].(map[string]any)
		if !ok {
			t.Fatal("the sh schema carries no properties")
		}
		timeout, ok := properties["t"].(map[string]any)
		if !ok {
			t.Fatal("the sh schema carries no t property")
		}
		description, _ := timeout["description"].(string)
		return description
	}
	t.Fatal("the sh tool is not defined")
	return ""
}

// TestShTimeoutDefaultIsTwoMinutes pins the bound a foreground sh call runs
// under when the model names no `t`: two minutes, so an ordinary build or test
// suite is not killed at the old sixty seconds.
func TestShTimeoutDefaultIsTwoMinutes(t *testing.T) {
	if bound := shTimeoutSeconds(map[string]any{"cmd": "go build ./..."}); bound != 120 {
		t.Fatalf("t unset: bound is %d, want 120", bound)
	}
	// A zero or negative figure has always gone to the ceiling rather than the
	// default (the old code read `seconds <= 0` as "unbounded intent"); that
	// is unchanged, so this test pins it rather than the default.
	if bound := shTimeoutSeconds(map[string]any{"cmd": "true", "t": float64(0)}); bound != commandCeilingSeconds {
		t.Fatalf("t = 0: bound is %d, want the ceiling %d", bound, commandCeilingSeconds)
	}
}

// TestShTimeoutCeilingIsTenMinutes pins both edges of the ceiling, which is the
// chat engine's own (bare.BashCeilingSeconds): a request for exactly 600 s is
// honoured rather than clamped, and anything past it is cut to 600.
func TestShTimeoutCeilingIsTenMinutes(t *testing.T) {
	for _, test := range []struct {
		name  string
		args  map[string]any
		want  int
		plain string
	}{
		{"600 is accepted", map[string]any{"cmd": "true", "t": float64(600)}, 600, `{"cmd":"true","t":600}`},
		{"601 is clamped", map[string]any{"cmd": "true", "t": float64(601)}, 600, `{"cmd":"true","t":601}`},
		{"900 is clamped", map[string]any{"cmd": "true", "t": float64(900)}, 600, `{"cmd":"true","t":900}`},
	} {
		if bound := shTimeoutSeconds(test.args); bound != test.want {
			t.Errorf("%s: bound is %d, want %d", test.name, bound, test.want)
		}
		// The same reading through the argument string the model actually sends.
		var decoded map[string]any
		if err := json.Unmarshal([]byte(test.plain), &decoded); err != nil {
			t.Fatal(err)
		}
		if bound := shTimeoutSeconds(decoded); bound != test.want {
			t.Errorf("%s: decoded %s gives bound %d, want %d", test.name, test.plain, bound, test.want)
		}
	}
}

// TestShExecuteRunsUnderRequestedBound proves the bound reaches the process
// through the real tool entry point: a command that outlives the seconds it
// asked for is killed, and the message names that figure. (The clamp of a
// figure past the ceiling is pinned at the seam above, not here, because
// proving it end to end would mean a ten-minute sleep.)
func TestShExecuteRunsUnderRequestedBound(t *testing.T) {
	result := NewToolbox(workspace(t), "1", nil).Execute(t.Context(), "sh", `{"cmd":"sleep 30","t":1}`)
	if !result.timedOut {
		t.Fatalf("a sleeping command was not timed out: %s", result.Content)
	}
	if want := "command timed out after 1s"; !strings.Contains(result.Content, want) {
		t.Errorf("message %q does not name the bound %q", result.Content, want)
	}
}

// TestShSchemaNamesTimeoutDefaultAndCeiling pins that the model is told the
// real figures, interpolated from the constants rather than typed, so the two
// can never disagree.
func TestShSchemaNamesTimeoutDefaultAndCeiling(t *testing.T) {
	description := shTimeoutDescription(t)
	for _, want := range []string{
		"default " + itoa(defaultCommandSeconds),
		"at most " + itoa(commandCeilingSeconds),
		"or 900 with bg",
	} {
		if !strings.Contains(description, want) {
			t.Errorf("t description %q does not name %q", description, want)
		}
	}
	if strings.Contains(description, "default 60") {
		t.Errorf("t description %q still advertises the retired sixty-second default", description)
	}
}

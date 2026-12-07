package exec

import (
	"context"
	"strings"
	"testing"
)

// The toolbox's sh runs with nobody to ask, so a command that changes who may
// reach something is refused, foreground and background alike (t-4ne5).
func TestShRefusesAChangeOfAccess(t *testing.T) {
	tools, _ := backgroundToolbox(t)
	for _, args := range []string{
		`{"cmd":"canvas members add cv_1 did:key:me --role editor"}`,
		`{"cmd":"canvas invite cv_1 did:key:other","bg":true}`,
	} {
		result := tools.Execute(context.Background(), "sh", args)
		if !result.IsError || !strings.Contains(result.Content, "changes who may reach") {
			t.Fatalf("sh %s = %+v, want the access refusal", args, result)
		}
	}
}

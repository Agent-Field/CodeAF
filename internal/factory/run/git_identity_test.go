package run

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestGitIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, person, wantName, wantEmail string
	}{
		{"starter", "abir", "abir", "abir@users.noreply.github.com"},
		{"normalized", "@OctoCat", "octocat", "octocat@users.noreply.github.com"},
		{"no person", "", "codeaf", "codeaf@users.noreply.github.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := factory.Item{Starter: tc.person}
			name, email := GitIdentity(it)
			if name != tc.wantName || email != tc.wantEmail {
				t.Fatalf("GitIdentity(%q) = %q <%q>, want %q <%q>", tc.person, name, email, tc.wantName, tc.wantEmail)
			}
			if want := "GIT_AUTHOR_NAME=" + tc.wantName; StepGitEnvironment(it)[0] != want {
				t.Fatalf("StepGitEnvironment starts with %q, want %q (the two must agree)", StepGitEnvironment(it)[0], want)
			}
		})
	}
}

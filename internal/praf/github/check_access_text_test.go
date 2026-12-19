package github

import (
	"strings"
	"testing"
)

// GitHub offers fine-grained personal access tokens no Checks permission, so
// a refusal must never ask for it: it names what each token can still fix.
func TestCheckAccessErrorTextNamesOnlyOfferedPermissions(t *testing.T) {
	const prefix = "This GitHub token can't read check results for acme/api."
	const runsFix = " GitHub offers fine-grained personal access tokens no Checks permission, so read check runs with the job's person signed in to GitHub again, a GitHub App with Checks: read, or a classic token with the repo scope."
	const statusesFix = " Give it the Commit statuses: read permission or use a GitHub App with that permission."
	for _, tc := range []struct {
		name string
		err  CheckAccessError
		want string
	}{
		{"check runs denied", CheckAccessError{RunsDenied: true, Repository: "acme/api"}, prefix + runsFix},
		{"commit statuses denied", CheckAccessError{StatusesDenied: true, Repository: "acme/api"}, prefix + statusesFix},
		{"both denied", CheckAccessError{RunsDenied: true, StatusesDenied: true, Repository: "acme/api"}, prefix + " Give it the Commit statuses: read permission." + runsFix},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := tc.err
			got := e.Error()
			if got != tc.want {
				t.Fatalf("text:\n got %q\nwant %q", got, tc.want)
			}
			if !strings.HasPrefix(got, prefix) {
				t.Fatalf("missing the sentence jobs are found by: %q", got)
			}
			for _, forbidden := range []string{"Give it the Checks: read", "Checks: read permission"} {
				if strings.Contains(got, forbidden) {
					t.Fatalf("asks for a permission GitHub does not offer fine-grained tokens (%q): %q", forbidden, got)
				}
			}
			if tc.err.RunsDenied && !strings.Contains(got, "no Checks permission") {
				t.Fatalf("check-run refusal does not say why: %q", got)
			}
			if tc.err.StatusesDenied && !strings.Contains(got, "Commit statuses: read permission") {
				t.Fatalf("status refusal does not name its permission: %q", got)
			}
		})
	}
}

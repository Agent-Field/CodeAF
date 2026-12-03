package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ONLY THE OPERATOR SETS A REPOSITORY'S JOB BRANCH PREFIX: a signed-in member
// is refused before anything is read or kept.
func TestOnlyTheOperatorSetsAJobBranchPrefix(t *testing.T) {
	f, priya, _ := teamsFixture(t)
	fx := "fx"
	f.request(t, "PUT", "/v1/repos/acme/web/branch-prefix", priya, api.RepoBranchPrefix{Prefix: &fx}, 403, nil)
}

package serve

import (
	"errors"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// checkReadHook stands in for the members' GitHub access and counts the
// times the server asked it.
func checkReadHook(t *testing.T, keys map[string]string, err error) *int {
	t.Helper()
	calls := 0
	previous := memberGitHubHook
	memberGitHubHook = func(handle string) (string, error) {
		calls++
		if err != nil {
			return "", err
		}
		return keys[handle], nil
	}
	t.Cleanup(func() { memberGitHubHook = previous })
	return &calls
}

// THE SERVER LENDS A JOB'S PERSON THEIR OWN GITHUB ACCESS for the one read of
// that job's check runs its own connection is refused: the answer is the
// member's access on a team server, "" for a member with none, the lookup's
// error as is, and always "" (asking nobody) on a personal factory.
func TestCheckReadAccessIsTheMembersGitHubAccessOnATeamServer(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	calls := checkReadHook(t, map[string]string{"abir": "gh-abir"}, nil)
	key, err := f.h.CheckReadAccess("abir")
	if err != nil || key != "gh-abir" {
		t.Fatalf("abir's check read access = %q, %v; want gh-abir", key, err)
	}
	if key, err := f.h.CheckReadAccess("santosh"); err != nil || key != "" {
		t.Fatalf("a member with no access = %q, %v; want none", key, err)
	}
	if *calls != 2 {
		t.Fatalf("the server asked the members' access %d times; want 2", *calls)
	}
}

func TestCheckReadAccessPassesALookupErrorThrough(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	checkReadHook(t, nil, errors.New("the session store is closed"))
	if _, err := f.h.CheckReadAccess("abir"); err == nil || err.Error() != "the session store is closed" {
		t.Fatalf("a failed lookup = %v; want its error", err)
	}
}

func TestCheckReadAccessIsNoneOnAPersonalFactory(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	calls := checkReadHook(t, map[string]string{"abir": "gh-abir"}, errors.New("must not be asked"))
	key, err := f.h.CheckReadAccess("abir")
	if err != nil || key != "" {
		t.Fatalf("a personal factory lent %q, %v; want none", key, err)
	}
	if *calls != 0 {
		t.Fatalf("a personal factory asked for a member's access %d times", *calls)
	}
}

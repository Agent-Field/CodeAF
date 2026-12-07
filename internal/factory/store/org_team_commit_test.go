package store

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestTeamExecutionPolicySeparatesTriggersAndRefusesAmbiguousDefault(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const team = "tm_test"
	_, err = st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_test"] = factory.OrgWorkstream{Name: "Project", Owner: factory.WorkstreamOwner{Kind: "team", ID: team}, Jobs: []int{1}}
		return []string{"ws_test"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.PatchOrgTeamResourcePolicy(team, 0, map[string][]string{"triggers": {}})
	if err != nil {
		t.Fatal(err)
	}
	for _, origin := range []factory.Origin{"", factory.OriginChat, "terminal", "jira"} {
		it := factory.Item{ID: 1, Repo: "acme/api", Origin: origin}
		if err := st.CheckJobTeamExecution(it, ""); err != nil {
			t.Errorf("origin %q with no external source reference: %v", origin, err)
		}
	}
	trigger := factory.Item{ID: 1, Repo: "acme/api", Origin: "jira", SourceRef: "jira:123"}
	if err := st.CheckJobTeamExecution(trigger, ""); !errors.Is(err, ErrOrgTeamResourceDenied) {
		t.Errorf("external trigger: %v", err)
	}
	if _, err := st.PatchOrgTeamResourcePolicy(team, p.Revision, map[string][]string{"pipelines": {"acme/api:default", "acme/api:checks"}}); err != nil {
		t.Fatal(err)
	}
	job := factory.Item{ID: 1, Repo: "acme/api", SelectedPipeline: "default"}
	if err := st.CheckJobTeamExecution(job, ""); !errors.Is(err, ErrOrgTeamResourceDenied) {
		t.Errorf("saved default alias must fail closed: %v", err)
	}
	if err := st.CheckJobTeamExecution(job, "checks"); err != nil {
		t.Errorf("named pipeline was refused: %v", err)
	}
}

func TestCollectionCommitRejectsRevokedMembershipAndProject(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ChangeTeams(func(teams *[]Team) error {
		*teams = []Team{{ID: "tm_test", Members: []string{"mia"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_test"] = factory.OrgWorkstream{Name: "Team project", Owner: factory.WorkstreamOwner{Kind: "team", ID: "tm_test"}}
		return []string{"ws_test"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	canSee := func(factory.OrgWorkstream, TeamCollectionAccess) bool { return true }
	row := factory.OrgTeamCollection{ID: "tc_test", Team: "tm_test", Owner: "mia", Name: "Release", Projects: []string{"ws_test"}}
	if _, err := st.SaveOrgTeamCollection(row, 0, true, false, canSee); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		ws := all["ws_test"]
		ws.Owner = factory.WorkstreamOwner{Kind: "person", ID: "someone"}
		all["ws_test"] = ws
		return []string{"ws_test"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveOrgTeamCollection(row, 0, true, false, canSee); !errors.Is(err, ErrOrgTeamResourceDenied) {
		t.Errorf("replay with a revoked project: %v", err)
	}
	row.ID, row.Projects = "tc_new", nil
	started, result := make(chan struct{}), make(chan error, 1)
	err = st.underLock(filepath.Join(st.root, teamResourceFile+".lock"), func() error {
		go func() {
			close(started)
			_, err := st.SaveOrgTeamCollection(row, 0, true, false, canSee)
			result <- err
		}()
		<-started
		return st.ChangeTeams(func(teams *[]Team) error {
			(*teams)[0].Members = nil
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrOrgTeamResourceDenied) {
		t.Errorf("create after membership revocation: %v", err)
	}
	rows, err := st.OrgTeamCollections("tm_test", false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("refusal mutated collections: %v %v", rows, err)
	}
}

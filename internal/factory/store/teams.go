package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// teamsFile keeps the organization's teams beside its go-ahead policies. It is
// not a number, so [Store.List] never reads it as a job.
const (
	teamsFile = "factory-teams.json"
	teamsLock = "factory-teams.lock"
)

// Team is one group of people inside an organization (GET /v1/teams). Members
// are GitHub handles, normalized and sorted; a team with nobody in it keeps an
// empty list, never null.
type Team struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Members   []string  `json:"members"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// CreatedBy is the handle of the operator who made the team; absent for
	// a team made before it was kept.
	CreatedBy string `json:"created_by,omitempty"`
	// Description is one line about the team; Lead is the member who leads
	// it. Both are set by an operator, and Lead is always one of Members. A
	// lead who leaves the team stops leading it.
	Description string `json:"description,omitempty"`
	Lead        string `json:"lead,omitempty"`
	// Intake is where requests to the team land, absent when it takes none.
	Intake *TeamIntake `json:"intake,omitempty"`
}

// TeamIntake is where requests sent to a team land: one open workstream the
// team owns, and the member who receives them ("" is that workstream's own
// owner of incoming work).
type TeamIntake struct {
	Workstream string `json:"workstream"`
	Receiver   string `json:"receiver,omitempty"`
	// Review holds every request for the team's lead (else its receiver) to
	// take or turn down before work on it starts.
	Review bool `json:"review,omitempty"`
}

// LetGo takes handle out of the team, and out of leading it or receiving its
// requests.
func (t *Team) LetGo(handle string) {
	t.Members = slices.DeleteFunc(t.Members, func(m string) bool { return m == handle })
	if t.Lead == handle {
		t.Lead = ""
	}
	if t.Intake != nil && t.Intake.Receiver == handle {
		t.Intake.Receiver = ""
	}
}

// Teams are every team this organization keeps, in the order they were saved.
// An organization that never made one answers none, never an error.
//
// A FILE THAT CANNOT BE READ IS AN ERROR, NOT AN EMPTY SET: a team list that
// silently came back empty would show a person outside every team they are in.
func (st *Store) Teams() ([]Team, error) {
	raw, err := os.ReadFile(filepath.Join(st.root, teamsFile))
	if errors.Is(err, os.ErrNotExist) {
		return []Team{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Team
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("the organization's teams cannot be read")
	}
	if out == nil {
		out = []Team{}
	}
	for i := range out {
		if out[i].Members == nil {
			out[i].Members = []string{}
		}
	}
	return out, nil
}

// ChangeTeams rewrites the whole team list under a cross-process lock. change
// sees the teams kept now and edits them in place; an error from it writes
// nothing, so a refused change is never half-saved.
func (st *Store) ChangeTeams(change func(*[]Team) error) error {
	return st.underLock(filepath.Join(st.root, teamsLock), func() error {
		all, err := st.Teams()
		if err != nil {
			return err
		}
		if err := change(&all); err != nil {
			return err
		}
		raw, err := json.Marshal(all)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, teamsFile), append(raw, '\n'))
	})
}

// ErrTeamTakesNothing is a team with no intake, or whose intake workstream
// was archived or moved to another owner since it was named.
var ErrTeamTakesNothing = errors.New("this team takes no requests")

// TeamIntakeTarget is where a request to team id lands now: its open intake
// workstream, and who receives it (the named receiver while still a member,
// else the workstream's own owner of incoming work, else everyone).
func (st *Store) TeamIntakeTarget(id string) (factory.OrgWorkstream, factory.TaskOwner, error) {
	teams, err := st.Teams()
	if err != nil {
		return factory.OrgWorkstream{}, factory.TaskOwner{}, err
	}
	at := slices.IndexFunc(teams, func(t Team) bool { return t.ID == id })
	if at < 0 || teams[at].Intake == nil {
		return factory.OrgWorkstream{}, factory.TaskOwner{}, ErrTeamTakesNothing
	}
	team := teams[at]
	ws, ok, err := st.Workstream(team.Intake.Workstream)
	if err != nil {
		return factory.OrgWorkstream{}, factory.TaskOwner{}, err
	}
	if !ok || ws.ArchivedAt != nil || ws.Space || ws.Owner.Kind != "team" || ws.Owner.ID != id {
		return factory.OrgWorkstream{}, factory.TaskOwner{}, ErrTeamTakesNothing
	}
	ws.ID = team.Intake.Workstream
	if r := team.Intake.Receiver; r != "" && slices.Contains(team.Members, r) {
		return ws, factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: r, Name: r}, nil
	}
	if o := ws.RulesOrDefault().DefaultOwner; o.Kind == factory.RulesOwnerPerson && o.ID != "" {
		name := o.Name
		if name == "" {
			name = o.ID
		}
		return ws, factory.TaskOwner{Kind: factory.TaskOwnerPerson, ID: o.ID, Name: name}, nil
	}
	return ws, factory.TaskOwner{Kind: factory.TaskOwnerEveryone}, nil
}

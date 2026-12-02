package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

// seatRoles saves the person's three roles.
func seatRoles(t *testing.T, backend *appBackend) {
	t.Helper()
	for _, name := range []string{"product", "design", "marketing"} {
		if _, err := backend.RoleCreate(appwire.RoleCreate{Name: name, Instructions: "Own the " + name + " work; start nothing until asked."}); err != nil {
			t.Fatal(err)
		}
	}
}

func seatedCard(t *testing.T, rec *appRecorder, agent string) appwire.Ask {
	t.Helper()
	i := rec.waitFor(t, 5*time.Second, func(event string, data any) bool {
		opened, ok := data.(appwire.AskOpened)
		return ok && opened.Ask.Agent == agent && opened.Ask.Subkind == appwire.SubkindCrewProposal
	})
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return rec.data[i].(appwire.AskOpened).Ask
}

// THE CREW THE PERSON NAMED IS THE CREW PROPOSED: /helpers seat @product,
// @design and @marketing raises a card of exactly those saved roles, with no
// model asked, and Start makes the crew with each role seated.
func TestAppCrewProposeSeatsTheNamedSavedRoles(t *testing.T) {
	conv := &proposingConversation{fakeConversation: &fakeConversation{}, answer: helpersProposal}
	backend, rec, agent := proposingBackend(t, conv)
	seatRoles(t, backend)
	// Each seated member is its own conversation, as it is live: the rig's
	// one transcript would make the three one agent.
	minted := 0
	dir := t.TempDir()
	backend.mint = func(_ string, before ...func(string) error) (string, error) {
		minted++
		path := filepath.Join(dir, fmt.Sprintf("m%07d", minted), "transcript.jsonl")
		for _, hook := range before {
			if hook != nil {
				if err := hook(path); err != nil {
					return "", err
				}
			}
		}
		return path, nil
	}

	if err := backend.CrewProposeSeat(agent.ID, []string{"@product", "@design", "marketing"}, "ship the game"); err != nil {
		t.Fatal(err)
	}
	ask := seatedCard(t, rec, agent.ID)
	if len(conv.questions()) != 0 {
		t.Fatalf("a seated proposal asked the model: %q", conv.questions())
	}
	p := ask.Proposal
	if p == nil || len(p.Helpers) != 3 || p.Goal != "ship the game" {
		t.Fatalf("the seated card = %+v", ask)
	}
	for i, want := range []string{"product", "design", "marketing"} {
		if h := p.Helpers[i]; h.Handle != want || h.Role != want || !strings.Contains(h.Brief, "Own the "+want) {
			t.Fatalf("helper %d = %+v", i, h)
		}
	}

	crew, err := backend.CrewCreate(appwire.CrewCreate{From: "proposal", Proposal: strings.TrimPrefix(ask.ID, appProposalAskPrefix)})
	if err != nil {
		t.Fatal(err)
	}
	roles, err := backend.Roles()
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) != 3 {
		t.Fatalf("Start made new roles instead of seating the saved ones: %+v", roles)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		seated := 0
		roles, _ = backend.Roles()
		for _, r := range roles {
			for _, c := range r.Copies {
				if c.Crew == crew.ID {
					seated++
				}
			}
		}
		if seated == 3 {
			break
		}
		if time.Now().After(deadline) {
			got, _ := backend.CrewGet(crew.ID)
			t.Fatalf("%d of 3 saved roles seated in %+v", seated, got.Members)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A role the person never saved is refused by name, and no card is raised.
func TestAppCrewProposeSeatRefusesAnUnsavedRole(t *testing.T) {
	conv := &proposingConversation{fakeConversation: &fakeConversation{}}
	backend, _, agent := proposingBackend(t, conv)
	seatRoles(t, backend)
	err := backend.CrewProposeSeat(agent.ID, []string{"@product", "@sales"}, "")
	if err == nil || !strings.Contains(err.Error(), "@sales") {
		t.Fatalf("an unsaved role = %v", err)
	}
}

// THE CONVERSATION CAN RAISE THE CARD: every app conversation's door carries
// crew_propose, and its call raises the same seated card.
func TestAppCrewToolRaisesTheSeatedCard(t *testing.T) {
	conv := &proposingConversation{fakeConversation: &fakeConversation{}}
	backend, rec, agent := proposingBackend(t, conv)
	seatRoles(t, backend)
	door := &appClientToolDoor{backend: backend, agent: agent.ID, crew: true}
	_, sets := door.ClientToolSets()
	if len(sets) != 1 || sets[0].ID != appCrewToolSet || sets[0].Tools[0].Name != appCrewToolName {
		t.Fatalf("the door's sets = %+v", sets)
	}
	if strings.Contains(sets[0].Instructions, "Teams menu") && !strings.Contains(sets[0].Instructions, "no Teams menu") {
		t.Fatalf("the instructions point at a menu the app does not have: %s", sets[0].Instructions)
	}
	args, _ := json.Marshal(map[string]any{"seat": []string{"@product", "@design", "@marketing"}})
	answer, err := door.CallClientTool(t.Context(), session.ClientToolCall{Set: appCrewToolSet, Name: appCrewToolName, Args: args})
	if err != nil || answer.IsError {
		t.Fatalf("crew_propose = %+v %v", answer, err)
	}
	if ask := seatedCard(t, rec, agent.ID); ask.Proposal == nil || len(ask.Proposal.Helpers) != 3 {
		t.Fatalf("the tool's card = %+v", ask)
	}
}

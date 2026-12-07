package serve

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

// AN AGENT NEVER RE-APPROVES, EVEN WHERE THE POLICY WOULD LET IT ACT
// (integrator review of live8). The record a re-approval writes is what tells
// the owner's acceptance from the main agent's; an agent acting for its
// sponsor, the job's own owner, under a scope that holds every verb, is
// refused by the door itself, and nothing is written.
func TestAnAgentCannotReapproveEvenWithFullScope(t *testing.T) {
	o := newWSOrg(t)
	o.setAccessPolicy(t, func(p *acl.Policy) { p.Agents.Scopes = map[string]string{"afi": "full"} })
	if !o.h.agentMay("afi", jobVerbNeed(ReapproveVerb)) {
		t.Fatal("the policy does not hold the door's verb for the agent; the test would pass on the policy alone")
	}
	missing := factory.Claim{Text: "no secret is committed", Medium: "test"}
	it, err := o.h.config.Store.Create(factory.Item{Repo: "acme/api", Title: "legacy", Kind: factory.KindIssue, State: factory.StateLanded, Cap: 10,
		Assignee: "santosh", Publish: "pr", HeadCommit: "abc", Proof: []factory.Claim{missing},
		Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true, Until: factory.UntilProven}},
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "proof", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1,
			Result: &factory.StageResult{Done: true, Claims: []factory.Claim{missing}, Notes: []string{factory.AcceptedPrefix + " a fixture"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	body := accessAgentRequest(t, o, "POST", fmt.Sprintf("/v1/jobs/%d/%s", it.ID, ReapproveVerb), "santosh", "afi", map[string]string{"step": "proof"}, 403, nil)
	if !strings.Contains(body, "only the job's owner") {
		t.Fatalf("refused by %s; want the door's own refusal", body)
	}
	got, err := o.h.config.Store.Get(it.ID)
	if err != nil || got.Stream.Phases[0].Accepted != nil {
		t.Fatalf("an agent's call wrote %+v (%v)", got.Stream.Phases[0].Accepted, err)
	}
}

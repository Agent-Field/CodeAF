package store

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/automation"
)

// The same (action type, match) is one policy whose count climbs; another
// match is another policy.
func TestRecordPolicyUpsertsAndCounts(t *testing.T) {
	s := openTest(t)
	p := Policy{ActionType: "file_receipt", Match: map[string]string{"sender": "stripe.com", "kind": "receipt"}, Effect: EffectAct, Origin: PolicyAnswer}
	for i := 0; i < 3; i++ {
		if _, err := s.RecordPolicy(memCtx, memScope, p); err != nil {
			t.Fatal(err)
		}
	}
	other := p
	other.Match = map[string]string{"sender": "paddle.com"}
	if _, err := s.RecordPolicy(memCtx, memScope, other); err != nil {
		t.Fatal(err)
	}
	got, err := s.PoliciesFor(memCtx, memScope, "file_receipt")
	if err != nil || len(got) != 2 {
		t.Fatalf("policies %+v, %v", got, err)
	}
	byMatch := map[string]Policy{}
	for _, g := range got {
		byMatch[g.Match["sender"]] = g
	}
	if c := byMatch["stripe.com"]; c.Count != 3 || len(c.SeenAt) != 3 || c.Effect != EffectAct {
		t.Fatalf("stripe policy %+v", c)
	}
	if c := byMatch["paddle.com"]; c.Count != 1 {
		t.Fatalf("paddle policy %+v", c)
	}
	// A different word on the same match replaces the effect and restarts the count.
	p.Effect, p.Origin = EffectSuppress, PolicyDismissal
	flipped, err := s.RecordPolicy(memCtx, memScope, p)
	if err != nil || flipped.Effect != EffectSuppress || flipped.Count != 1 {
		t.Fatalf("flipped %+v, %v", flipped, err)
	}
	if _, err := s.RecordPolicy(memCtx, memScope, Policy{ActionType: "x", Effect: "nope", Origin: PolicyAnswer}); err == nil {
		t.Fatal("unknown effect accepted")
	}
	if got, _ := s.PoliciesFor(memCtx, afibrain.OrgScope("acme"), "file_receipt"); len(got) != 0 {
		t.Fatalf("org saw personal policies: %+v", got)
	}
}

// The trust ladder is the Automations ladder: asks first, earning on the first
// go, trusted after automation.TrustAfter go's or one "always"; "Don't do this
// again" or undo puts it back to the bottom and writes an ask policy.
func TestTrustLadderMatchesAutomations(t *testing.T) {
	s := openTest(t)
	if got, err := s.TrustOf(memCtx, memScope, "send_reply"); err != nil || got.Level != automation.TrustAsksFirst || got.Approved != 0 {
		t.Fatalf("default %+v, %v", got, err)
	}
	if automation.TrustAfter != 5 {
		t.Fatalf("the ladder length changed to %d; re-read automation.Answer", automation.TrustAfter)
	}
	want := []automation.Trust{automation.TrustEarning, automation.TrustEarning, automation.TrustEarning, automation.TrustEarning, automation.TrustTrusted}
	for i, w := range want {
		got, err := s.RecordApproval(memCtx, memScope, "send_reply", false)
		if err != nil || got.Level != w || got.Approved != i+1 {
			t.Fatalf("approval %d: %+v, %v (want %s)", i+1, got, err, w)
		}
	}

	always, err := s.RecordApproval(memCtx, memScope, "file_receipt", true)
	if err != nil || always.Level != automation.TrustTrusted || always.Approved != 1 {
		t.Fatalf("always %+v, %v", always, err)
	}

	down, err := s.Demote(memCtx, memScope, "send_reply", PolicyUndo)
	if err != nil || down.Level != automation.TrustAsksFirst || down.Approved != 0 {
		t.Fatalf("demoted %+v, %v", down, err)
	}
	pols, _ := s.PoliciesFor(memCtx, memScope, "send_reply")
	if len(pols) != 1 || pols[0].Effect != EffectAsk || pols[0].Origin != PolicyUndo {
		t.Fatalf("demote policy %+v", pols)
	}
	if _, err := s.Demote(memCtx, memScope, "send_reply", PolicyAnswer); err == nil {
		t.Fatal("demote with a non-dismissal origin accepted")
	}
	again, _ := s.RecordApproval(memCtx, memScope, "send_reply", false)
	if again.Level != automation.TrustEarning || again.Approved != 1 {
		t.Fatalf("after demote %+v", again)
	}

	// Scope wall: the org space starts at the bottom.
	if org, _ := s.TrustOf(memCtx, afibrain.OrgScope("acme"), "file_receipt"); org.Level != automation.TrustAsksFirst {
		t.Fatalf("org inherited personal trust: %+v", org)
	}
	all, _ := s.TrustLevels(memCtx, memScope)
	if len(all) != 2 {
		t.Fatalf("levels %+v", all)
	}
}

// A trusted action type stays trusted on a later go: in automations a trusted
// order never asks again, so no go can lower it.
func TestApprovalNeverLowersTrusted(t *testing.T) {
	s := openTest(t)
	if _, err := s.RecordApproval(memCtx, memScope, "file_receipt", true); err != nil {
		t.Fatal(err)
	}
	got, err := s.RecordApproval(memCtx, memScope, "file_receipt", false)
	if err != nil || got.Level != automation.TrustTrusted || got.Approved != 2 {
		t.Fatalf("after a later go %+v, %v", got, err)
	}
}

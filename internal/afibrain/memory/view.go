package memory

import (
	"context"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// FactRow is one fact on "What Afi remembers" with where it came from.
type FactRow struct {
	Fact        store.MemoryFact `json:"fact"`
	SourceLabel string           `json:"sourceLabel"`
}

// CommitmentRow is one open promise with where it came from.
type CommitmentRow struct {
	Commitment  store.Commitment `json:"commitment"`
	SourceLabel string           `json:"sourceLabel"`
}

// PolicyRow is one learned rule with where it came from.
type PolicyRow struct {
	Policy      store.Policy `json:"policy"`
	SourceLabel string       `json:"sourceLabel"`
}

// TrustRow is one action type's ladder with where it came from.
type TrustRow struct {
	Trust       store.TrustLevel `json:"trust"`
	SourceLabel string           `json:"sourceLabel"`
}

// MemoryView is the "What Afi remembers" page for one scope.
type MemoryView struct {
	Facts       []FactRow       `json:"facts"`
	Commitments []CommitmentRow `json:"commitments"`
	Policies    []PolicyRow     `json:"policies"`
	Trust       []TrustRow      `json:"trust"`
}

// ListMemory reads everything Afi remembers in scope, each row labelled with
// its source.
func ListMemory(ctx context.Context, st *store.Store, scope afibrain.Scope) (MemoryView, error) {
	if !scope.Valid() {
		return MemoryView{}, afibrain.ErrScopeWall
	}
	var v MemoryView
	facts, err := st.CurrentFacts(ctx, scope, store.FactFilter{})
	if err != nil {
		return v, err
	}
	for _, f := range facts {
		v.Facts = append(v.Facts, FactRow{Fact: f, SourceLabel: factLabel(f)})
	}
	cs, err := st.OpenCommitments(ctx, scope, store.CommitmentFilter{})
	if err != nil {
		return v, err
	}
	for _, c := range cs {
		label := c.SourceSubject
		if label == "" {
			label = "you"
		}
		v.Commitments = append(v.Commitments, CommitmentRow{Commitment: c, SourceLabel: label})
	}
	ps, err := st.Policies(ctx, scope)
	if err != nil {
		return v, err
	}
	for _, p := range ps {
		v.Policies = append(v.Policies, PolicyRow{Policy: p, SourceLabel: policyLabel(p.Origin)})
	}
	ts, err := st.TrustLevels(ctx, scope)
	if err != nil {
		return v, err
	}
	for _, t := range ts {
		label := "your approvals"
		if t.Approved == 0 {
			label = "you asked Afi to ask first"
		}
		v.Trust = append(v.Trust, TrustRow{Trust: t, SourceLabel: label})
	}
	return v, nil
}

func factLabel(f store.MemoryFact) string {
	switch f.Origin {
	case afibrain.OriginMigrated:
		return "memory note"
	case afibrain.OriginUser:
		return "you"
	case afibrain.OriginAnswer:
		return "your answer"
	}
	if f.SourceSubject != "" {
		return f.SourceSubject
	}
	return "Afi noticed"
}

func policyLabel(origin string) string {
	switch origin {
	case store.PolicyAnswer:
		return "your answer"
	case store.PolicyDismissal:
		return "you dismissed it"
	case store.PolicyUndo:
		return "you undid it"
	}
	return "you"
}

package memory

// pending.go is AFI-ARCHITECTURE §14.8 (owner, 3 Dec): a record the engine
// would file (a charge that asks nothing) stays open only when typed
// evidence shows a decision on it is pending. Triage keeps the sender's
// own choice (a question with options is never filed); this reads a stated
// policy. With neither, it is filed. The person's history of answering on
// that kind of item is not read: on the held-out weeks it kept records
// open that their oracles file.

import (
	"context"
	"fmt"

	"github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
)

// ActionFileRecord is the action a filing policy is about: filing a record
// of a kind that asks nothing. Match holds "kind".
const ActionFileRecord = "record_file"

// FilePolicy is a stated filing policy for kind: EffectAsk keeps every
// record of it open for the person, EffectAct files them.
func FilePolicy(kind afibrain.Kind, effect string) store.Policy {
	return store.Policy{ActionType: ActionFileRecord, Match: map[string]string{"kind": string(kind)},
		Effect: effect, Origin: store.PolicyExplicit}
}

// DecisionPending says why a record of kind waits for the person, "" when no stated policy shows a decision is pending.
func DecisionPending(ctx context.Context, st *store.Store, scope afibrain.Scope, kind afibrain.Kind) (string, error) {
	ps, err := st.PoliciesFor(ctx, scope, ActionFileRecord)
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if p.Match["kind"] != string(kind) {
			continue
		}
		if p.Effect == store.EffectAsk {
			return fmt.Sprintf("you asked to decide each %s before it is filed", kind), nil
		}
		return "", nil
	}
	return "", nil
}

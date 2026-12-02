package run

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestMergeClaimsStampsTheReportingRound(t *testing.T) {
	it := &factory.Item{Stream: &factory.Stream{}}
	it.Stream.Phases = []factory.Phase{{Name: "build", Round: 1}, {Name: "proof", Round: 2}}
	it.Stream.Cur = 1
	mergeClaims(it, []factory.Claim{{Text: "it is fast", OK: true, Evidence: "bench"}})
	it.Stream.Phases[1].Round = 3
	mergeClaims(it, []factory.Claim{{Text: "it starts", OK: true, Evidence: "log"}})
	if len(it.Proof) != 2 || it.Proof[0].Round != 2 || it.Proof[1].Round != 3 {
		t.Fatalf("proof = %+v", it.Proof)
	}
}

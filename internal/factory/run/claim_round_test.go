package run

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestMergeClaimsStampsTheReportingRound(t *testing.T) {
	bare := &factory.Item{}
	mergeClaims(bare, []factory.Claim{{Text: "it builds", OK: true, Evidence: "log"}})
	if len(bare.Proof) != 1 || bare.Proof[0].Round != 0 {
		t.Fatalf("a job with no run: proof = %+v", bare.Proof)
	}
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

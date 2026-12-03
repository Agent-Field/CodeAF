package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

var proofShot = factory.ClaimFile{ID: strings.Repeat("ab", 32), Name: "proof-live.png", Media: "image/png", Size: 4096, Width: 1280, Height: 800}

// A claim's files reach a reader as evidence.files, in the words the desk
// opens them by, and read back as the same files.
func TestAClaimsFilesCrossTheWireAsEvidenceFiles(t *testing.T) {
	claim := factory.Claim{Text: "the slider bounces", OK: true, Evidence: "see proof-live.png", Medium: "screenshot",
		Files: []factory.ClaimFile{proofShot, {ID: strings.Repeat("cd", 32), Name: "run.log", Media: "text/plain; charset=utf-8", Size: 12}}}
	job := FromItem(factory.Item{ID: 1, Num: 1, Proof: []factory.Claim{claim}})
	raw, err := json.Marshal(job.Claims[0].Evidence)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"kind":"screenshot","ref":"see proof-live.png","files":[` +
		`{"id":"` + proofShot.ID + `","name":"proof-live.png","media":"image/png","size":4096,"width":1280,"height":800},` +
		`{"id":"` + strings.Repeat("cd", 32) + `","name":"run.log","media":"text/plain; charset=utf-8","size":12}]}`
	if string(raw) != want {
		t.Fatalf("evidence = %s\nwant      %s", raw, want)
	}
	if back := toClaim(fromClaim(claim)); !back.Same(claim) {
		t.Fatalf("a claim crossed the wire as %+v", back)
	}
}

// A worker sends a claim's files only to a factory that admits them: an
// older factory decodes reports strictly and would refuse the whole one.
func TestAWorkerSendsClaimFilesOnlyWhereAdmitted(t *testing.T) {
	claim := factory.Claim{Text: "the slider bounces", OK: true, Evidence: "shot", Medium: "screenshot", Files: []factory.ClaimFile{proofShot}}
	report := factory.RunReport{Claims: []factory.Claim{claim}, Stages: []factory.StageReport{{Name: "proof", Result: &factory.StageResult{Done: true, Claims: []factory.Claim{claim}}}}}
	older := FromRunReport(report, ReportAdmits{})
	if older.Claims[0].Evidence.Files != nil || older.Steps[0].Result.Claims[0].Evidence.Files != nil {
		t.Fatal("claim files were sent to a factory that does not admit them")
	}
	admits := WorkerJob(factory.Item{ID: 1, Num: 1}).ReportAdmits()
	if !admits.ClaimFiles {
		t.Fatal("a worker's pull does not admit claim files")
	}
	newer := ToWorkerReport(FromRunReport(report, admits))
	if !newer.Claims[0].Same(claim) || !newer.Stages[0].Result.Claims[0].Same(claim) {
		t.Fatalf("claim files were lost on the way: %+v", newer.Claims)
	}
	if len(report.Claims[0].Files) != 1 {
		t.Fatal("stripping an older factory's report wrote through to the run's own claims")
	}
}

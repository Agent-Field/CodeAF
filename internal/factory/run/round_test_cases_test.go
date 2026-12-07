package run

import (
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// EACH TRY OF A CHECK KEEPS ITS TEST CASES: the check's own output names
// every test it ran with its verdict, its time and, for a failure, the file
// and line the test failed at. The round line keeps them per try, the job's
// steps serve them, and a worker's report carries them in the step's result
// only to a factory that admits them.
func TestEachTryOfACheckKeepsItsTestCases(t *testing.T) {
	output := "=== RUN   TestAdd\n--- PASS: TestAdd (0.01s)\n=== RUN   TestSub\n    sub_test.go:42: want 2, got 3\n--- FAIL: TestSub (0.20s)\n=== RUN   TestSkip\n    skip_test.go:9: later\n--- SKIP: TestSkip (0.00s)\nFAIL\nFAIL\texample.com/calc\t0.3s\n"
	cases := ReadTestCases(output)
	if len(cases) != 3 {
		t.Fatalf("cases = %+v", cases)
	}
	if c := cases[1]; c.Name != "TestSub" || c.Verdict != factory.TestFailed || c.Seconds != 0.2 || c.Where != "sub_test.go:42" {
		t.Fatalf("failed case = %+v", c)
	}
	if c := cases[0]; c.Verdict != factory.TestPassed || c.Where != "" {
		t.Fatalf("passed case = %+v", c)
	}
	if c := cases[2]; c.Verdict != factory.TestSkipped || c.Where != "" {
		t.Fatalf("skipped case = %+v", c)
	}
	json := `{"Action":"run","Package":"example.com/calc","Test":"TestMul"}
{"Action":"output","Package":"example.com/calc","Test":"TestMul","Output":"    mul_test.go:7: wrong\n"}
{"Action":"fail","Package":"example.com/calc","Test":"TestMul","Elapsed":1.5}
`
	if got := ReadTestCases(json); len(got) != 1 || got[0].Package != "example.com/calc" || got[0].Where != "mul_test.go:7" || got[0].Seconds != 1.5 || got[0].Verdict != factory.TestFailed {
		t.Fatalf("json cases = %+v", got)
	}
	if ReadTestCases("ok\n") != nil {
		t.Fatal("output naming no test made up cases")
	}

	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	check := factory.Stage{Name: "test", Kind: factory.StageCheck}
	it := &factory.Item{Stages: []factory.Stage{check}, Stream: &factory.Stream{Phases: []factory.Phase{{Name: "test", Kind: factory.StageCheck, State: factory.PhaseRunning, Round: 1}}}}
	foldResult(it, check, 0, factory.StageResult{Chat: "c1", Cases: cases}, now)
	factory.NoteRound(&it.Stream.Phases[0], factory.RoundLinesMost, factory.RoundLine{Round: 1, Chat: "c1", At: now})
	if got := it.Stream.Phases[0].Rounds[0].Cases; len(got) != 3 || got[1].Where != "sub_test.go:42" {
		t.Fatalf("round cases = %+v", got)
	}
	job := api.FromItem(*it)
	if len(job.Steps) != 1 || len(job.Steps[0].Rounds) != 1 || len(job.Steps[0].Rounds[0].Cases) != 3 {
		t.Fatalf("job steps = %+v", job.Steps)
	}

	res := factory.StageResult{Cases: cases}
	r := factory.RunReport{Stages: []factory.StageReport{{Name: "test", Round: 1, Result: &res, Rounds: it.Stream.Phases[0].Rounds}}}
	if got := api.FromRunReport(r, api.ReportAdmits{TestCases: true}); got.Steps[0].Result == nil || len(got.Steps[0].Result.Cases) != 3 || len(got.Steps[0].Rounds[0].Cases) != 0 {
		t.Fatalf("admitted report = %+v", got.Steps[0])
	}
	if got := api.FromRunReport(r, api.ReportAdmits{}); got.Steps[0].Result == nil || got.Steps[0].Result.Cases != nil {
		t.Fatalf("an older factory was sent cases: %+v", got.Steps[0].Result)
	}
	if !api.WorkerJob(factory.Item{}).TestCases {
		t.Fatal("a worker's job does not admit test cases")
	}
}

package run

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// A RETURN TO BACKLOG IS EXPLAINED ONCE, AND ALWAYS. The generic line stands
// down only for a reason this completion just wrote or one that says the job's
// recorded failure; a failure line left from an earlier step explains nothing
// about the return.
func TestABacklogReturnIsExplainedOnceAndAlways(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	earlier := now.Add(-time.Minute)
	const refusal = "Runner refused this job: sam has no GitHub access on this server."
	for _, tc := range []struct {
		name    string
		log     []factory.LogLine
		failure string
		want    string // "" is: the last line stays the last line
	}{
		{"a stale failure from an earlier step", []factory.LogLine{{At: earlier, Tone: "fail", Text: "tests failed: 2 of 40"}}, "", "Runner returned this job to Backlog without completing it"},
		{"a failure line that is not the recorded one", []factory.LogLine{{At: earlier, Tone: "fail", Text: "tests failed: 2 of 40"}}, refusal, "Runner ended this job without completing it: " + refusal},
		{"the worker's refusal, reported before", []factory.LogLine{{At: earlier, Tone: "fail", Text: refusal}}, refusal, ""},
		{"the worker's refusal with no recorded failure", []factory.LogLine{{At: earlier, Tone: "fail", Text: factory.RefusedLine + "the day rail is $1 and today's spend has reached it"}}, "", ""},
		{"a reason this completion wrote", []factory.LogLine{{At: now, Tone: "fail", Text: "Runner shut down."}}, "", ""},
		{"no log at all", nil, "", "Runner returned this job to Backlog without completing it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := &factory.Item{State: factory.StateRunning, Stream: &factory.Stream{Log: append([]factory.LogLine(nil), tc.log...)}}
			if tc.failure != "" {
				it.Failure = &factory.Failure{Detail: tc.failure}
			}
			before := len(it.Stream.Log)
			if err := FinishReport(it, factory.StateNew, now); err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(it.Stream.Log) != before {
					t.Fatalf("a second explanation was added: %q", it.Stream.Log[len(it.Stream.Log)-1].Text)
				}
				return
			}
			if len(it.Stream.Log) != before+1 || !strings.Contains(it.Stream.Log[before].Text, tc.want) {
				t.Fatalf("log = %+v, want one added line saying %q", it.Stream.Log, tc.want)
			}
		})
	}
}

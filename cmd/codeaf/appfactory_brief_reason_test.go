package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory"
)

// A BRIEF THAT COULD NOT BE WRITTEN SAYS WHY (live round 6). Every step's
// brief read "Couldn't update the brief after …" and no brief call was made:
// the job's manager could not be opened, and that refusal was kept only as
// not_open. The brief now keeps the refusal's own words, so the app can say
// the real reason (here the day's crew cap) instead of only that it failed.
func TestABriefTheManagerCouldNotOpenForSaysWhy(t *testing.T) {
	s := newLocalSetup(t)
	st := s.start()
	floor := s.backend.local.host.floor
	refusal := errors.New("today's crew spend ($0.42) has reached the daily cap of $0.20 · raise it or turn it off with /crew cap, or wait until midnight")
	s.backend.open = func(appOpenAsk) (*appConn, error) { return nil, refusal }
	it, err := floor.Create(factory.Item{Tier: factory.TierOwner, Repo: "acme/api", Num: 7, Title: "Fix retries", Kind: factory.KindIssue, State: factory.StateNeedsYou, Cap: 1,
		Stream: &factory.Stream{Phases: []factory.Phase{{Name: "plan", Kind: factory.StageChat, State: factory.PhaseDone, Round: 1, Result: &factory.StageResult{Done: true, Output: "a plan"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	var got appwire.FactoryJobBriefWritten
	s.must("factory.job_brief_write", map[string]any{"factory": st.Factory, "job": it.ID}, &got)
	if got.Kept {
		t.Fatalf("a brief was kept with no manager: %+v", got)
	}
	var read appwire.FactoryJobBrief
	s.must("factory.job_brief", map[string]any{"factory": st.Factory, "job": it.ID}, &read)
	if read.Status != factory.BriefStatusFailed || !strings.Contains(read.Failure, "daily cap of $0.20") {
		t.Fatalf("the failed brief says %q (%s); want the refusal's own words", read.Failure, read.Status)
	}
}

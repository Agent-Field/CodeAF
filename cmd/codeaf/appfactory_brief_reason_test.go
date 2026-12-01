package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/session"
	"github.com/Agent-Field/codeaf/internal/stated"
)

// A BRIEF THAT COULD NOT BE WRITTEN SAYS WHY (live round 6). Every step's
// brief read "Couldn't update the brief after …" and no brief call was made:
// the job's manager could not be opened, and that refusal was kept only as
// not_open. The brief now keeps the refusal's own words, so the app can say
// the real reason (here the day's crew cap) instead of only that it failed.
//
// ONLY WORDS WRITTEN FOR A PERSON ARE KEPT (integrator review): an upstream
// error's own text goes to the log, and the brief keeps its typed reason.
//
// THE CODE AND THE WORDS ARE KEPT APART (integrator review): failure stays
// the reason code the desk acts on (over_budget offers Raise the limit), and
// the safe words travel beside it in failure_detail. A typed cap refusing the
// manager's open is over_budget, not not_open.
func TestABriefTheManagerCouldNotOpenForSaysWhy(t *testing.T) {
	home := t.TempDir()
	for name, c := range map[string]struct {
		refusal   error
		code      string
		words     string
		wordsNone bool
	}{
		"the day's crew cap": {refusal: config.CrewAtCapError(home), code: session.ErrandOverBudget, words: "has reached the daily cap"},
		"a stated reason":    {refusal: stated.New("the manager is not set up for this factory"), code: appwire.ErrandNotOpen, words: "not set up for this factory"},
		"an upstream error":  {refusal: errors.New(`provider 502: {"error":"upstream /srv/keys"}`), code: appwire.ErrandNotOpen, wordsNone: true},
	} {
		t.Run(name, func(t *testing.T) {
			read := briefFailureRead(t, c.refusal)
			if read.Status != factory.BriefStatusFailed || read.Failure != c.code {
				t.Fatalf("the failed brief's code is %q (%s); want %q", read.Failure, read.Status, c.code)
			}
			if c.wordsNone && read.FailureDetail != "" || !strings.Contains(read.FailureDetail, c.words) || strings.Contains(read.FailureDetail, "/srv") {
				t.Fatalf("the failed brief's words are %q; want %q", read.FailureDetail, c.words)
			}
		})
	}
}

func briefFailureRead(t *testing.T, refusal error) appwire.FactoryJobBrief {
	s := newLocalSetup(t)
	st := s.start()
	floor := s.backend.local.host.floor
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
	return read
}

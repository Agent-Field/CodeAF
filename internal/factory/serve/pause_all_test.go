package serve

import (
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestPauseAllChecksEachVisibleJob(t *testing.T) {
	var held []int
	o := newWSOrg(t, func(s *factory.Seam) {
		s.Load = func() (factory.Snapshot, error) {
			return factory.Snapshot{Items: []factory.Item{
				{ID: 1, Repo: "acme/api", State: factory.StateQueued, Assignee: "abir"},
				{ID: 2, Repo: "acme/api", State: factory.StateQueued, Assignee: "mia"},
			}}, nil
		}
		s.Hold = func(id int, on bool) error {
			if !on {
				t.Fatal("batch resumed a job")
			}
			held = append(held, id)
			return nil
		}
	})
	var got struct {
		Paused  []int
		Refused []struct {
			Job    int
			Reason string
		}
	}
	o.do(t, "abir", "POST", "/v1/jobs/pause-all", -1, nil, 200, &got)
	if !slices.Equal(held, []int{1}) || !slices.Equal(got.Paused, []int{1}) ||
		len(got.Refused) != 1 || got.Refused[0].Job != 2 || !strings.Contains(got.Refused[0].Reason, "mia") {
		t.Fatalf("pause receipt = %+v, held = %v", got, held)
	}
}

func TestResumeAllChecksEachVisiblePausedJob(t *testing.T) {
	var resumed []int
	o := newWSOrg(t, func(s *factory.Seam) {
		s.Load = func() (factory.Snapshot, error) {
			return factory.Snapshot{Items: []factory.Item{
				{ID: 1, Repo: "acme/api", State: factory.StateRunning, Assignee: "abir", Stream: &factory.Stream{Paused: true}},
				{ID: 2, Repo: "acme/api", State: factory.StateQueued, Assignee: "mia", Stream: &factory.Stream{Paused: true}},
				{ID: 3, Repo: "acme/api", State: factory.StateQueued, Assignee: "abir"},
			}}, nil
		}
		s.Hold = func(id int, on bool) error {
			if on {
				t.Fatal("batch paused a job")
			}
			resumed = append(resumed, id)
			return nil
		}
	})
	var got struct {
		Resumed []int
		Refused []struct{ Job int }
	}
	o.do(t, "abir", "POST", "/v1/jobs/resume-all", -1, nil, 200, &got)
	if !slices.Equal(got.Resumed, []int{1}) || !slices.Equal(resumed, got.Resumed) ||
		len(got.Refused) != 1 || got.Refused[0].Job != 2 {
		t.Fatalf("resume receipt = %+v, resumed = %v", got, resumed)
	}
}

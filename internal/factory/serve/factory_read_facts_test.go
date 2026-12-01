package serve

import (
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestFactoryQueueReadKeepsSchedulerOrderAcrossSearch(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	older := f.now.Add(-time.Hour)
	f.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{
			{ID: 1, Kind: factory.KindIssue, State: factory.StateQueued, Created: older, Title: "needle", Assignee: "owner"},
			{ID: 2, Kind: factory.KindIssue, State: factory.StateQueued, Created: f.now, Marked: true, Assignee: "owner"},
			{ID: 3, Kind: factory.KindIssue, State: factory.StateNew, Num: 3, Repo: "acme/api", Title: "needle intake", Origin: "github"},
		}}, nil
	}
	var q struct {
		Jobs []struct {
			Title         string `json:"title"`
			QueuePosition int    `json:"queue_position"`
			Triage        bool   `json:"unassigned_intake"`
		} `json:"jobs"`
	}
	f.request(t, "GET", "/v1/queue?q=needle", "operator-secret", nil, 200, &q)
	if len(q.Jobs) != 2 {
		t.Fatalf("searched jobs: %+v", q.Jobs)
	}
	for _, job := range q.Jobs {
		switch job.Title {
		case "needle":
			if job.QueuePosition != 2 || job.Triage {
				t.Fatalf("queued job: %+v", job)
			}
		case "needle intake":
			if job.QueuePosition != 0 || !job.Triage {
				t.Fatalf("intake job: %+v", job)
			}
		default:
			t.Fatalf("unexpected job: %+v", job)
		}
	}
}

func TestFactoryQueueReadReportsRecordedRunEvidence(t *testing.T) {
	f := peopleV2Setup(t, "team")
	f.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{
			{ID: 1, Kind: factory.KindIssue, State: factory.StateShipped, Repo: "acme/api", SelectedPipeline: "quick", Stream: &factory.Stream{Started: f.now.Add(-time.Minute), Ended: f.now, Spent: 2}},
			{ID: 2, Kind: factory.KindIssue, State: factory.StateNew, Repo: "acme/api", SelectedPipeline: "quick", Stream: &factory.Stream{Started: f.now.Add(-2 * time.Minute), Ended: f.now, Spent: 3}, Failure: &factory.Failure{Step: "verify", Code: "test_failed"}},
			{ID: 3, Kind: factory.KindIssue, State: factory.StateNew, Repo: "acme/api", SelectedPipeline: "quick"},
		}}, nil
	}
	var q struct {
		HasRecordedRuns bool `json:"has_recorded_runs"`
		SetupClaim      struct {
			Login string `json:"login"`
		} `json:"setup_claim"`
		PipelinePerformance []struct {
			Pipeline         string         `json:"pipeline"`
			Runs             int            `json:"runs"`
			DurationMS       int64          `json:"duration_ms"`
			SpentUSD         float64        `json:"spent_usd"`
			MedianSpentUSD   float64        `json:"median_spent_usd"`
			MedianDurationMS float64        `json:"median_duration_ms"`
			StopsByStep      map[string]int `json:"stops_by_step"`
		} `json:"pipeline_performance"`
	}
	f.request(t, "GET", "/v1/queue?q=absent", "operator-secret", nil, 200, &q)
	if !q.HasRecordedRuns || q.SetupClaim.Login != "owner" || len(q.PipelinePerformance) != 1 {
		t.Fatalf("recorded evidence: %+v", q)
	}
	row := q.PipelinePerformance[0]
	if row.Pipeline != "quick" || row.Runs != 2 || row.DurationMS != 180000 || row.SpentUSD != 5 || row.MedianSpentUSD != 2.5 || row.MedianDurationMS != 90000 || row.StopsByStep["verify"] != 1 {
		t.Fatalf("pipeline evidence: %+v", row)
	}
}

func TestFactoryQueueReadPlacesKnownJobSpendForTheWholeFloor(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	f.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{
			{ID: 1, Repo: "acme/api", Created: f.now.AddDate(0, 0, -6), ChatSpent: 2},
			{ID: 2, Created: f.now, ChatSpent: 3, SpentCleared: 1},
			{ID: 3, Repo: "acme/api", Created: f.now.AddDate(0, 0, -7), ChatSpent: 4},
		}}, nil
	}
	var q struct {
		Week struct {
			From  string  `json:"from"`
			To    string  `json:"to"`
			Total float64 `json:"total_usd"`
		} `json:"week_job_spend"`
	}
	f.request(t, "GET", "/v1/queue?q=absent", "operator-secret", nil, 200, &q)
	if q.Week.From != "2026-10-05" || q.Week.To != "2026-10-11" || q.Week.Total != 6 {
		t.Fatalf("week job spend: %+v", q.Week)
	}
}

func TestFactoryRunnerReadExposesTheRecordedActiveSlot(t *testing.T) {
	f := peopleV2Setup(t, "team")
	job := f.add(t, "owner")
	var runner api.RunnerAttached
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", api.RunnerAttach{Runner: "desktop", Name: "desktop", Owner: "owner", Kind: api.RunnerMac, Slots: 2}, 201, &runner)
	f.request(t, "GET", "/v1/runners/pull", runner.Credential, nil, 200, nil)
	var got struct {
		Runners []struct {
			ActiveSlots []struct {
				ID  string `json:"id"`
				Job int    `json:"job"`
			} `json:"active_slots"`
		} `json:"runners"`
	}
	raw := f.request(t, "GET", "/v1/runners", "operator-secret", nil, 200, &got)
	if len(got.Runners) != 1 || len(got.Runners[0].ActiveSlots) != 1 {
		t.Fatalf("runner slots: %+v", got)
	}
	slot := got.Runners[0].ActiveSlots[0]
	if slot.ID != runner.WorkerID || slot.Job != job.ID || strings.Contains(raw, runner.Credential) {
		t.Fatalf("active slot: %+v", slot)
	}
}

func TestFactoryQueueReadWithholdsWholeFloorFactsFromNarrowView(t *testing.T) {
	h, clock, github := visibilityFloor(t, map[string]map[string]bool{"reader": {"acme/api": true}})
	token := signViewer(t, h, github, clock, "reader")
	w := identityRequest(h, "GET", "/v1/queue", "", token, nil)
	if w.Code != 200 {
		t.Fatalf("queue: %d %s", w.Code, w.Body)
	}
	for _, field := range []string{`"queue_position"`, `"week_job_spend"`, `"setup_claim"`} {
		if strings.Contains(w.Body.String(), field) {
			t.Fatalf("narrow queue exposed %s", field)
		}
	}
}

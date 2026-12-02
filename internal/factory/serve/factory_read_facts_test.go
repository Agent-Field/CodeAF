package serve

import (
	"encoding/json"
	"fmt"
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

func TestFactoryQueuePerformanceIncludesFinishedRunWithOpenPR(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	f.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{{
			ID: 1, Kind: factory.KindIssue, Repo: "acme/api", SelectedPipeline: "quick", State: factory.StateShipped,
			PullRequest: &factory.PullRequest{State: factory.PROpen},
			Stream:      &factory.Stream{Started: f.now.Add(-time.Minute), Ended: f.now},
		}}}, nil
	}
	var q api.Queue
	f.request(t, "GET", "/v1/queue", "operator-secret", nil, 200, &q)
	if len(q.Jobs) != 1 || q.Jobs[0].State != "running" || len(q.PipelinePerformance) != 1 || q.PipelinePerformance[0].Runs != 1 {
		t.Fatalf("open PR pipeline samples: %+v", q.PipelinePerformance)
	}
}

func TestFactoryWeekJobSpendUsesLocalCivilDates(t *testing.T) {
	for _, zone := range []string{"America/Havana", "Pacific/Kiritimati", "Pacific/Pago_Pago", "UTC"} {
		t.Run(zone, func(t *testing.T) {
			loc, err := time.LoadLocation(zone)
			if err != nil {
				t.Fatal(err)
			}
			f := peopleV2Setup(t, "solo")
			at := func(day, hour, minute int) time.Time { return time.Date(2027, 3, day, hour, minute, 0, 0, loc) }
			f.now = at(14, 12, 0)
			f.h.seam.Load = func() (factory.Snapshot, error) {
				return factory.Snapshot{Items: []factory.Item{
					{ID: 1, Created: at(7, 23, 59), ChatSpent: 10},
					{ID: 2, Created: at(8, 0, 0), ChatSpent: 1},
					{ID: 3, Created: at(14, 23, 59), ChatSpent: 2},
					{ID: 4, Created: at(15, 0, 0), ChatSpent: 20},
				}}, nil
			}
			var q api.Queue
			f.request(t, "GET", "/v1/queue", "operator-secret", nil, 200, &q)
			w := q.WeekJobSpend
			if w == nil || w.From != "2027-03-08" || w.To != "2027-03-14" || w.TotalUSD != 3 {
				t.Fatalf("civil week: %+v", w)
			}
		})
	}
}

func TestFactoryQueueBoundsOptionalPerformanceFacts(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	var items []factory.Item
	for i := 0; i < 130; i++ {
		items = append(items, factory.Item{ID: i + 1, SelectedPipeline: fmt.Sprintf("pipeline-%03d", i),
			Stream: &factory.Stream{Started: f.now.Add(-time.Minute), Ended: f.now}})
	}
	f.h.seam.Load = func() (factory.Snapshot, error) { return factory.Snapshot{Items: items}, nil }
	var q struct {
		Truncated   bool                      `json:"pipeline_performance_truncated"`
		Performance []api.PipelinePerformance `json:"pipeline_performance"`
	}
	f.request(t, "GET", "/v1/queue?q=absent", "operator-secret", nil, 200, &q)
	if !q.Truncated || len(q.Performance) != 128 || q.Performance[0].Pipeline != "pipeline-000" {
		t.Fatalf("pipeline response: %d rows, truncated=%v", len(q.Performance), q.Truncated)
	}
}

func TestFactoryQueueKeepsBaseReplyUnderDeskReadLimit(t *testing.T) {
	f := peopleV2Setup(t, "solo")
	item := factory.Item{ID: 1, Kind: factory.KindIssue, State: factory.StateNew,
		Repo: "acme/api", Origin: factory.OriginTerminal, Title: "Queue frame", RouteRefused: strings.Repeat("r", 1024)}
	finished := factory.Item{ID: 2, Kind: factory.KindIssue, State: factory.StateShipped, Repo: "acme/api",
		SelectedPipeline: "quick", Stream: &factory.Stream{Started: f.now.Add(-time.Minute), Ended: f.now}}
	f.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{item, finished}}, nil
	}
	var base api.Queue
	f.request(t, "GET", "/v1/queue", "operator-secret", nil, 200, &base)
	if len(base.PipelinePerformance) != 1 || !base.HasRecordedRuns || base.Jobs[0].RouteRefusal == "" {
		t.Fatalf("small response omitted optional facts")
	}
	base.WeekJobSpend, base.HasRecordedRuns, base.PipelinePerformance = nil, false, nil
	base.Jobs[0].RouteRefusal = ""
	small, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	// With one body copy in the queue job, the established fields and the
	// newline occupy eight bytes less than the actual transport limit.
	const limit = 8 << 20
	item.Body = strings.Repeat("x", limit-len(small)-len(`,"body":""`)-1-8)
	var got api.Queue
	raw := f.request(t, "GET", "/v1/queue", "operator-secret", nil, 200, &got)
	if len(raw) != limit-8 || len(got.Jobs) != 2 || len(got.PipelinePerformance) != 0 || got.Jobs[0].Desk == nil ||
		len(got.Jobs[0].Desk.Body) != len(item.Body) || got.Jobs[0].RouteRefusal != "" {
		t.Fatalf("queue boundary: %d bytes, %d jobs", len(raw), len(got.Jobs))
	}
}

func TestFactoryQueueReadCountsMergedRunsAndProofTime(t *testing.T) {
	f := peopleV2Setup(t, "team")
	proof := func(started time.Time, took time.Duration) []factory.Phase {
		return []factory.Phase{{Name: "code", State: factory.PhaseDone}, {Name: factory.ProofName, State: factory.PhaseDone, Started: started, At: started.Add(took)}}
	}
	start := f.now.Add(-time.Hour)
	f.h.seam.Load = func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{
			{ID: 1, Kind: factory.KindIssue, State: factory.StateShipped, Repo: "acme/api", SelectedPipeline: "quick",
				Stream:      &factory.Stream{Started: start, Ended: f.now, Phases: proof(start, time.Minute)},
				PullRequest: &factory.PullRequest{State: factory.PRMerged, MergedAt: f.now}},
			{ID: 2, Kind: factory.KindIssue, State: factory.StateShipped, Repo: "acme/api", SelectedPipeline: "quick",
				Stream:      &factory.Stream{Started: start, Ended: f.now, Phases: proof(start, 3*time.Minute)},
				PullRequest: &factory.PullRequest{State: factory.PROpen}},
			{ID: 3, Kind: factory.KindIssue, State: factory.StateNew, Repo: "acme/api", SelectedPipeline: "quick",
				Stream: &factory.Stream{Started: start, Ended: f.now}, Failure: &factory.Failure{Step: "code", Code: "test_failed"}},
		}}, nil
	}
	var q struct {
		Performance []struct {
			Runs          int      `json:"runs"`
			Merged        *int     `json:"merged"`
			Proved        *int     `json:"proved"`
			MedianProofMS *float64 `json:"median_proof_ms"`
		} `json:"pipeline_performance"`
	}
	f.request(t, "GET", "/v1/queue", "operator-secret", nil, 200, &q)
	if len(q.Performance) != 1 {
		t.Fatalf("rows: %+v", q.Performance)
	}
	row := q.Performance[0]
	if row.Runs != 3 || row.Merged == nil || *row.Merged != 1 || row.Proved == nil || *row.Proved != 2 ||
		row.MedianProofMS == nil || *row.MedianProofMS != 120000 {
		t.Fatalf("merged and proof: runs=%d merged=%v proved=%v proof=%v", row.Runs, row.Merged, row.Proved, row.MedianProofMS)
	}
}

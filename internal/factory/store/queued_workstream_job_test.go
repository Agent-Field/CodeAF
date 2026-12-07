package store

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// AN ADMISSION KEPT BEFORE ITS STATUS WAS IS NOT GUESSED: a workstream's
// pending effects made before the admitted column existed gain it empty. A
// job still as it was admitted answers its own status; one changed since
// answers unknown, never the status it has now.
func TestAnAdmissionKeptWithoutItsStatusIsUnknownOnceItsJobHasChanged(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_a"] = factory.OrgWorkstream{Name: "A", Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}}
		return []string{"ws_a"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	admit := func(marker string) factory.Item {
		t.Helper()
		made, _, err := st.CreateQueuedWorkstreamJob(factory.Item{Repo: "acme/api", Title: "Retry deliveries", State: factory.StateQueued,
			CreateMarker: marker, Ask: &factory.JobAsk{Text: "Saved conversation", By: "abir"}}, "ws_a", func(factory.OrgWorkstream) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return made
	}
	unchanged, changed := admit("m1"), admit("m2")
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		t.Fatalf("workstream database: %v", err)
	}
	if _, err := db.Exec(`ALTER TABLE workstream_job_effects DROP COLUMN admitted`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := addWorkstreamJobEffectsAdmitted(db); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Update(changed.ID, func(cur *factory.Item) error {
		cur.State, cur.QKind, cur.AskedFirstReason = factory.StateNeedsYou, factory.QKindAskFirst, factory.ReadOnlyHoldReason
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	finished := func(job int) WorkstreamJobAdmission {
		t.Helper()
		got := WorkstreamJobAdmission("not finished")
		if err := st.FinishQueuedWorkstreamJob(job, func(_ string, _ int, _ string, admitted WorkstreamJobAdmission) error {
			got = admitted
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := finished(unchanged.ID); got != AdmittedStarted {
		t.Fatalf("an unchanged job's kept admission = %q, want %q", got, AdmittedStarted)
	}
	if got := finished(changed.ID); got != AdmittedUnknown {
		t.Fatalf("a changed job's kept admission = %q, want unknown", got)
	}
}

// AN ADMISSION KEEPS ITS STATUS: a held job and a queued job answer the status
// they were admitted with after each has become the other.
func TestAnAdmissionAnswersTheStatusItWasAdmittedWith(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
		all["ws_a"] = factory.OrgWorkstream{Name: "A", Owner: factory.WorkstreamOwner{Kind: "person", ID: "abir"}}
		return []string{"ws_a"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	queued := factory.Item{Repo: "acme/api", Title: "Retry deliveries", State: factory.StateQueued,
		CreateMarker: "m1", Ask: &factory.JobAsk{Text: "Saved conversation", By: "abir"}}
	held := queued
	held.CreateMarker = "m2"
	held.State, held.QKind, held.AskedFirstReason = factory.StateNeedsYou, factory.QKindAskFirst, factory.ReadOnlyHoldReason
	var made [2]factory.Item
	for i, it := range []factory.Item{queued, held} {
		if made[i], _, err = st.CreateQueuedWorkstreamJob(it, "ws_a", func(factory.OrgWorkstream) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	swap := func(cur *factory.Item) error {
		if factory.ReadOnlyHeld(*cur) {
			cur.State, cur.QKind, cur.AskedFirstReason = factory.StateQueued, "", ""
		} else {
			cur.State, cur.QKind, cur.AskedFirstReason = factory.StateNeedsYou, factory.QKindAskFirst, factory.ReadOnlyHoldReason
		}
		return nil
	}
	for _, it := range made {
		if err := st.Update(it.ID, swap); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []WorkstreamJobAdmission{AdmittedStarted, AdmittedHeld} {
		var got WorkstreamJobAdmission
		if err := st.FinishQueuedWorkstreamJob(made[i].ID, func(_ string, _ int, _ string, admitted WorkstreamJobAdmission) error {
			got = admitted
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("job %d's admission = %q, want %q", made[i].ID, got, want)
		}
	}
}

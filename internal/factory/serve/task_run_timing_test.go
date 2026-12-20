package serve

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A fresh run that ends with its task Done is kept as history; a resumed one
// and one that did not finish are not.
func TestAFreshRunThatFinishedIsKeptForTheNextForecast(t *testing.T) {
	o, path := taskOrg(t, "edit")
	afiAcceptsItsOwnWork(t, o, "santosh", path)
	afi := factory.TaskDoneBy{Kind: factory.TaskByAfi}
	wsID := strings.TrimPrefix(path, "/v1/workstreams/")
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	finished := o.task(t, "santosh", path, api.TaskCreate{Title: "Done one", DoneBy: afi})
	resumed := o.task(t, "santosh", path, api.TaskCreate{Title: "Resumed one", DoneBy: afi})
	open := o.task(t, "santosh", path, api.TaskCreate{Title: "Still going", DoneBy: afi})
	for _, id := range []string{finished.ID, resumed.ID} {
		d := &agentDoor{h: o.h, id: wsID, asker: "santosh"}
		if _, err := d.Work(context.Background(), "ws_task_update", json.RawMessage(`{"task":"`+id+`","state":"done","handoff":"did it"}`)); err != nil {
			t.Fatal(err)
		}
	}
	put := func(task string, resumes int) {
		if err := o.st.PutTaskRun(store.TaskRun{WS: wsID, Task: task, Owner: "srv_a", Starter: "santosh",
			Started: start.Format(time.RFC3339Nano), Beat: start.Format(time.RFC3339Nano), Resumes: resumes}); err != nil {
			t.Fatal(err)
		}
	}
	put(finished.ID, 0)
	put(resumed.ID, 1)
	put(open.ID, 0)
	end := start.Add(25 * time.Minute)
	for _, id := range []string{finished.ID, resumed.ID, open.ID} {
		if err := o.st.ObserveTaskRunEnd(wsID, id, "srv_a", end); err != nil {
			t.Fatal(err)
		}
	}
	got, err := o.st.TaskRunTimings(factory.WorkstreamTask{WS: wsID, ID: "other", Owner: finished.Owner, CameFrom: finished.CameFrom})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != 25*time.Minute {
		t.Fatalf("timings = %v, want one of 25m", got)
	}
}

package worker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestStartRefusalCarriesItsReasonWhenReportIsLost(t *testing.T) {
	var completed api.WorkerDone
	j, _ := deliveryJob(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/report") {
			http.Error(w, "report lost", http.StatusServiceUnavailable)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/done") {
			_ = json.NewDecoder(r.Body).Decode(&completed)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	j.refuse(context.Background(), errors.New("could not confirm Stop before publishing"))
	if completed.State != api.StateBacklog || !strings.Contains(completed.Reason, "could not confirm Stop before publishing") {
		t.Fatalf("silent refusal completion: %+v", completed)
	}
}

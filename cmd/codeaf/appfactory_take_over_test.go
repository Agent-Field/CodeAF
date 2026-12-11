package main

import (
	"context"
	"encoding/json"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TAKE OVER IS REFUSED FOR GOOD ONLY WHERE THIS MACHINE NEVER SERVES THE
// CHATS. Every row but this machine's own factory says so (false); the own
// factory says nothing, so the app's own rule decides and a reading taken
// while that factory resumes does not hide the button.
func TestTakeOverCapabilityIsFalseOnlyOffThisMachine(t *testing.T) {
	for _, row := range []appFactoryRow{{ID: "local", Local: true}, {ID: "org", URL: "https://factory.test"}} {
		job := api.Job{State: api.StateNeedsYou, Can: api.Can{Close: true}}
		presentJobControl(row, &job)
		raw, _ := json.Marshal(job.Can)
		var can map[string]any
		_ = json.Unmarshal(raw, &can)
		got, said := can["take_over"]
		if row.Local && said {
			t.Fatalf("this machine's own factory said take_over=%v; the app's rule must decide", got)
		}
		if !row.Local && got != false {
			t.Fatalf("%s capability=%s, want take_over false", row.ID, raw)
		}
	}
}

// A factory's own answer, and an older engine's, carry no take_over at all.
func TestTakeOverIsAbsentUnlessAnEngineSaysNo(t *testing.T) {
	raw, _ := json.Marshal(api.Can{Close: true})
	if strings.Contains(string(raw), "take_over") {
		t.Fatalf("a job's capabilities say take_over without an engine deciding: %s", raw)
	}
}

func TestOrganizationReadsNeverOfferTakeOver(t *testing.T) {
	h := newAppFactoryHub()
	h.sessions["org"] = appFactorySession{token: "fixture"}
	h.client = &http.Client{Transport: roundTripper(func(req *http.Request) (*http.Response, error) {
		body := `{"state":"needs_you","can":{"close":true,"take_over":true}}`
		if req.URL.Path == "/v1/queue" {
			body = `{"jobs":[` + body + `]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	row := appFactoryRow{ID: "org", URL: "https://factory.test"}
	h.rows, h.loaded = []appFactoryRow{row}, true
	var job api.Job
	if err := h.readWithCredential(context.Background(), row, "fixture", "/v1/jobs/1", appFactoryBody, &job); err != nil {
		t.Fatal(err)
	}
	if job.Can.TakeOver == nil || *job.Can.TakeOver {
		t.Fatal("job offered the refused action")
	}
	var queue api.Queue
	if err := h.readWithCredential(context.Background(), row, "fixture", "/v1/queue", appFactoryBody, &queue); err != nil {
		t.Fatal(err)
	}
	if queue.Jobs[0].Can.TakeOver == nil || *queue.Jobs[0].Can.TakeOver {
		t.Fatal("bulk selection offered the refused action")
	}

}

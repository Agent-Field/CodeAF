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

func TestTakeOverCapabilityUsesLocalHostRule(t *testing.T) {
	b := &appBackend{}
	h := b.factoryHub()
	b.local.running = true
	b.local.id = "local"
	b.local.host = &appFactoryHost{}
	for _, id := range []string{"local", "org"} {
		job := api.Job{State: api.StateNeedsYou, Can: api.Can{Close: true}}
		h.presentJobControl(id, &job)
		raw, _ := json.Marshal(job.Can)
		var can map[string]bool
		_ = json.Unmarshal(raw, &can)
		_, err := b.localHostOf(id)
		if allowed, ok := can["take_over"]; !ok || allowed != (err == nil) {
			t.Fatalf("%s capability=%s refusal=%v", id, raw, err)
		}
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
	if job.Can.TakeOver {
		t.Fatal("job offered the refused action")
	}
	var queue api.Queue
	if err := h.readWithCredential(context.Background(), row, "fixture", "/v1/queue", appFactoryBody, &queue); err != nil {
		t.Fatal(err)
	}
	if queue.Jobs[0].Can.TakeOver {
		t.Fatal("bulk selection offered the refused action")
	}

}

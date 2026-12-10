package agentfield

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type executionTransport func(*http.Request) (*http.Response, error)

func (fn executionTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func TestExecutionStatusReadsTheRootWithItsOwner(t *testing.T) {
	client := &Client{URL: "http://control.test", Owner: "factory", HTTP: &http.Client{Transport: executionTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/v1/executions/exec-root" || req.Header.Get("X-AgentField-Run-Owner") != "factory" {
			t.Fatalf("wrong execution read: %s owner=%s", req.URL, req.Header.Get("X-AgentField-Run-Owner"))
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"status":"failed"}`)), Header: http.Header{}}, nil
	})}}
	status, err := client.ExecutionStatus(context.Background(), "exec-root")
	if err != nil || status != "failed" {
		t.Fatalf("status=%s err=%v", status, err)
	}
}

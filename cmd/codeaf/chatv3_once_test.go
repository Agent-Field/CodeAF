package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/session"
)

func TestAHeadlessChatDoorWritesEveryEndingToStandardError(t *testing.T) {
	events := make(chan session.Event, 2)
	events <- session.Event{Kind: session.EventTextDelta, Text: "the reply"}
	events <- session.Event{Kind: session.EventNotice, Text: "finishing here · what was asked is done"}
	close(events)

	var stdout, stderr bytes.Buffer
	if err := drainOnceEvents(events, &stdout, &stderr); err != nil {
		t.Fatalf("drainOnceEvents: %v", err)
	}
	if got, want := stdout.String(), "the reply\n"; got != want {
		t.Fatalf("stdout = %q, want only the reply %q", got, want)
	}
	if got, want := stderr.String(), "finishing here · what was asked is done\n"; got != want {
		t.Fatalf("stderr = %q, want the ending %q", got, want)
	}
}

func captureStdio(t *testing.T, run func() error) (string, string, error) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prevOut, prevErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	var outBuf, errBuf bytes.Buffer
	outDone, errDone := make(chan struct{}), make(chan struct{})
	go func() { _, _ = io.Copy(&outBuf, outR); close(outDone) }()
	go func() { _, _ = io.Copy(&errBuf, errR); close(errDone) }()
	runErr := run()
	_ = outW.Close()
	_ = errW.Close()
	os.Stdout, os.Stderr = prevOut, prevErr
	<-outDone
	<-errDone
	_ = outR.Close()
	_ = errR.Close()
	return outBuf.String(), errBuf.String(), runErr
}

func TestChatOnceReportsApprovalModeAndSource(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.Error(w, "no catalog", 503)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"ok","choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)

	type tc struct {
		name         string
		projectJSON  string
		profileMode  string
		yolo         bool
		wantMode     string
		wantSource   string
		wantStderrFn func(workspace string) string
	}
	cases := []tc{
		{
			name:       "default",
			wantMode:   session.PostureAsk,
			wantSource: session.ApprovalSourceDefault,
			wantStderrFn: func(string) string {
				return "approvals: ask (default)"
			},
		},
		{
			name:        "project",
			projectJSON: `{"tools.approvalMode": "allow"}`,
			profileMode: "prompt",
			wantMode:    session.PostureAllow,
			wantSource:  session.ApprovalSourceProject,
			wantStderrFn: func(workspace string) string {
				return "approvals: allow (set by " + config.ProjectConfigPath(workspace) + ")"
			},
		},
		{
			name:       "flag",
			yolo:       true,
			wantMode:   session.PostureAllow,
			wantSource: session.ApprovalSourceFlag,
			wantStderrFn: func(string) string {
				return "approvals: allow (--yolo)"
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			profile := appDayProfile(t)
			freshEngineProcess(t)
			if c.profileMode != "" {
				profile = v3Profile(t, map[string]any{config.KeyToolApprovalMode: c.profileMode})
			}
			workspace := t.TempDir()
			if c.projectJSON != "" {
				path := config.ProjectConfigPath(workspace)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(c.projectJSON), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			file, err := appMint(workspace)
			if err != nil {
				t.Fatal(err)
			}
			gate := &v3ApprovalGate{workspace: workspace, profileDir: profile, headless: true}
			posture := ""
			if c.yolo {
				posture = session.PostureAllow
			}
			policy, guardian, err := gate.Build(posture)
			if err != nil {
				t.Fatal(err)
			}
			cfg := session.Config{
				Workspace:       workspace,
				Place:           session.Place{Dir: session.DirOf(file)},
				SessionFile:     file,
				Model:           "openai/gpt-4.1-mini",
				Sources:         modelsource.NewSet(modelsource.Connected{Source: modelsource.DefaultSource(model.URL), Key: "test-key", Address: model.URL}),
				ApprovalGate:    gate,
				ApprovalPolicy:  policy,
				ApprovalPosture: posture,
				Guardian:        guardian,
			}
			prior := chatOnceLive
			chatOnceLive = onceLive{json: true}
			t.Cleanup(func() { chatOnceLive = prior })

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			stdout, stderr, err := captureStdio(t, func() error {
				return runChatV3Once(ctx, cfg, workspace, "say done", "", false)
			})
			if err != nil {
				t.Fatalf("runChatV3Once: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
			}
			wantLine := c.wantStderrFn(workspace)
			if !strings.Contains(stderr, wantLine) {
				t.Fatalf("stderr = %q, want line containing %q", stderr, wantLine)
			}
			var got struct {
				OK             bool   `json:"ok"`
				ApprovalMode   string `json:"approval_mode"`
				ApprovalSource string `json:"approval_source"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("unmarshal stdout %q: %v", stdout, err)
			}
			if !got.OK || got.ApprovalMode != c.wantMode || got.ApprovalSource != c.wantSource {
				t.Fatalf("json = %+v, want ok=true approval_mode=%q approval_source=%q (raw: %s)", got, c.wantMode, c.wantSource, stdout)
			}
		})
	}
}

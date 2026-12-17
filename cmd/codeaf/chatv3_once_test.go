package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/remote"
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

// legacyPostureHost wraps a real session behind the older remote host surface
// that reported only ResolvedApprovalPosture with no source or file.
type legacyPostureHost struct {
	remote.WrappedAgent
	posture string
}

func (h legacyPostureHost) ApprovalDial() bool              { return true }
func (h legacyPostureHost) ResolvedApprovalPosture() string { return h.posture }

// submitFailHost wraps a real session and returns a Submit error while
// preserving ResolvedApproval so error envelopes can be verified.
type submitFailHost struct {
	remote.WrappedAgent
	approval session.ApprovalResolution
	err      error
}

func (h submitFailHost) ApprovalDial() bool                           { return true }
func (h submitFailHost) ResolvedApproval() session.ApprovalResolution { return h.approval }
func (h submitFailHost) ResolvedApprovalPosture() string              { return h.approval.Posture }
func (h submitFailHost) Submit(context.Context, string) (<-chan session.Event, error) {
	return nil, h.err
}

func TestHostOnceWritesJSONEnvelopeForSuccessAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name        string
		failStream  bool
		failSubmit  bool
		wantOK      bool
		wantStop    string
		wantAnswer  string
		wantErrText string
	}{
		{name: "success", wantOK: true, wantStop: "done", wantAnswer: "hosted answer"},
		{name: "stream-failure", failStream: true, wantOK: false, wantStop: "error"},
		{name: "submit-failure", failSubmit: true, wantOK: false, wantStop: "error", wantErrText: "submit rejected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
					http.Error(w, "no catalog", 503)
					return
				}
				if tc.failStream {
					http.Error(w, "scripted host failure", 400)
					return
				}
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"id":"ok","choices":[{"index":0,"delta":{"role":"assistant","content":"hosted answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":40,"completion_tokens":10,"cost":0.05}}`+"\n\ndata: [DONE]\n\n")
			}))
			t.Cleanup(model.Close)

			profile := v3Profile(t, map[string]any{config.KeyToolApprovalMode: "prompt"})
			freshEngineProcess(t)
			workspace := t.TempDir()
			projectFile := config.ProjectConfigPath(workspace)
			if err := os.MkdirAll(filepath.Dir(projectFile), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(projectFile, []byte(`{"tools.approvalMode": "allow"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			file, err := appMint(workspace)
			if err != nil {
				t.Fatal(err)
			}
			gate := &v3ApprovalGate{workspace: workspace, profileDir: profile, headless: true}
			policy, guardian, err := gate.Build("")
			if err != nil {
				t.Fatal(err)
			}
			farAgent, err := session.New(session.Config{
				Workspace:      workspace,
				Place:          session.Place{Dir: session.DirOf(file)},
				SessionFile:    file,
				Model:          "openai/gpt-4.1-mini",
				Sources:        modelsource.NewSet(modelsource.Connected{Source: modelsource.DefaultSource(model.URL), Key: "test-key", Address: model.URL}),
				ApprovalGate:   gate,
				ApprovalPolicy: policy,
				Guardian:       guardian,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = farAgent.Close() }()

			var wrapped remote.WrappedAgent = farAgent
			if tc.failSubmit {
				wrapped = submitFailHost{
					WrappedAgent: farAgent,
					approval:     farAgent.ResolvedApproval(),
					err:          errors.New("submit rejected"),
				}
			}
			loop, err := remote.Loopback(remote.Hello{Version: remote.Version, Headless: true}, remote.Options{
				Boot: func(remote.Hello) (*remote.Engine, error) {
					return &remote.Engine{Agent: wrapped, SessionFile: file, Headless: true}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer loop.Close()

			prior := chatOnceLive
			chatOnceLive = onceLive{json: true}
			t.Cleanup(func() { chatOnceLive = prior })

			stdout, stderr, runErr := captureStdio(t, func() error {
				return runHostOnce(loop.Client.Agent(), "say hello")
			})
			if tc.wantOK && runErr != nil {
				t.Fatalf("runHostOnce: %v\nstdout=%s\nstderr=%s", runErr, stdout, stderr)
			}
			if !tc.wantOK && runErr == nil {
				t.Fatalf("runHostOnce succeeded, want error containing %q\nstdout=%s", tc.wantErrText, stdout)
			}
			wantLine := "approvals: allow (set by " + projectFile + ")"
			if !strings.Contains(stderr, wantLine) {
				t.Fatalf("stderr = %q, want %q", stderr, wantLine)
			}
			var got struct {
				OK             bool            `json:"ok"`
				Stop           string          `json:"stop"`
				Answer         string          `json:"answer"`
				Model          string          `json:"model"`
				ApprovalMode   string          `json:"approval_mode"`
				ApprovalSource string          `json:"approval_source"`
				Error          string          `json:"error"`
				Tokens         *envelopeTokens `json:"tokens"`
				Spend          *float64        `json:"spend_usd"`
			}
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("hosted --once --json wrote non-JSON stdout %q: %v", stdout, err)
			}
			if got.OK != tc.wantOK || got.Stop != tc.wantStop || got.Answer != tc.wantAnswer {
				t.Fatalf("envelope = %+v, want ok=%t stop=%q answer=%q (raw: %s)", got, tc.wantOK, tc.wantStop, tc.wantAnswer, stdout)
			}
			if got.Model != "openai/gpt-4.1-mini" || got.ApprovalMode != session.PostureAllow || got.ApprovalSource != session.ApprovalSourceProject {
				t.Fatalf("envelope metadata = %+v, want model=openai/gpt-4.1-mini mode=allow source=project (raw: %s)", got, stdout)
			}
			if !tc.wantOK {
				if got.Error == "" || got.Error != runErr.Error() {
					t.Fatalf("envelope error = %q, want %q", got.Error, runErr.Error())
				}
				if tc.wantErrText != "" && !strings.Contains(got.Error, tc.wantErrText) {
					t.Fatalf("envelope error = %q, want %q", got.Error, tc.wantErrText)
				}
			}
			if got.Tokens == nil || got.Spend == nil {
				t.Fatalf("envelope missing usage accounting: %s", stdout)
			}
			if tc.wantOK {
				n := int(calls.Load())
				if n == 0 || got.Tokens.In != n*40 || got.Tokens.Out != n*10 || *got.Spend != float64(n)*0.05 {
					t.Fatalf("hosted usage = tokens %+v spend %v for %d calls", got.Tokens, *got.Spend, n)
				}
			}
		})
	}
}

func TestHostOnceOmitsSourceAttributionForLegacyHost(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.Error(w, "no catalog", 503)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"ok","choices":[{"index":0,"delta":{"role":"assistant","content":"legacy reply"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(model.Close)

	appDayProfile(t)
	freshEngineProcess(t)
	workspace := t.TempDir()
	file, err := appMint(workspace)
	if err != nil {
		t.Fatal(err)
	}
	farAgent, err := session.New(session.Config{
		Workspace:   workspace,
		Place:       session.Place{Dir: session.DirOf(file)},
		SessionFile: file,
		Model:       "openai/gpt-4.1-mini",
		Sources:     modelsource.NewSet(modelsource.Connected{Source: modelsource.DefaultSource(model.URL), Key: "test-key", Address: model.URL}),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = farAgent.Close() }()

	loop, err := remote.Loopback(remote.Hello{Version: remote.Version, Headless: true}, remote.Options{
		Boot: func(remote.Hello) (*remote.Engine, error) {
			return &remote.Engine{
				Agent:       legacyPostureHost{WrappedAgent: farAgent, posture: session.PostureAllow},
				SessionFile: file,
				Headless:    true,
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer loop.Close()

	prior := chatOnceLive
	chatOnceLive = onceLive{json: true}
	t.Cleanup(func() { chatOnceLive = prior })

	stdout, stderr, err := captureStdio(t, func() error {
		return runHostOnce(loop.Client.Agent(), "hello")
	})
	if err != nil {
		t.Fatalf("runHostOnce: %v\nstdout=%s\nstderr=%s", err, stdout, stderr)
	}
	if strings.Contains(stderr, "(default)") {
		t.Fatalf("legacy host without source falsely printed (default): %q", stderr)
	}
	if !strings.Contains(stderr, "approvals: allow\n") {
		t.Fatalf("stderr = %q, want bare %q", stderr, "approvals: allow\n")
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("unmarshal stdout %q: %v", stdout, err)
	}
	if got["approval_mode"] != session.PostureAllow {
		t.Fatalf("approval_mode = %v, want %q", got["approval_mode"], session.PostureAllow)
	}
	if _, present := got["approval_source"]; present {
		t.Fatalf("approval_source should be omitted for legacy host, got %v", got["approval_source"])
	}
}

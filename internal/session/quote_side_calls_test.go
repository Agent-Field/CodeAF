package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/provider"
)

type quotedJobBudget struct {
	liveBudgetStub
}

func (*quotedJobBudget) ModelQuote() (*provider.QuoteBudget, error) {
	return &provider.QuoteBudget{ID: "approved-job", USD: 1}, nil
}

type quotedMediaFixture struct {
	scriptedMedia
	ear scriptedEar
}

func (m *quotedMediaFixture) Transcribe(ctx context.Context, request provider.TranscriptionRequest) (*provider.TranscriptionResponse, error) {
	return m.ear.Transcribe(ctx, request)
}

func TestQuotedSideCallsRefuseUnpricedMediaAndKeepFreeReads(t *testing.T) {
	for _, tc := range []struct {
		name string
		job  bool
	}{
		{name: "explicit quote"},
		{name: "Factory job quote", job: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			media := &quotedMediaFixture{scriptedMedia: scriptedMedia{audio: []byte("mp3"), music: []byte("mp3"), video: []byte("mp4")}}
			client := &scriptedCompleter{}
			agent, workspace := newTestAgent(t, client, func(config *Config) {
				config.Media = media
				config.MediaModel = mediaModels(map[string]string{
					modalityImage: "paint/model", modalitySpeech: "talk/model", modalityMusic: "compose/model", modalityVideo: "film/model",
					roleSenseVision: "see/model", roleSenseTranscribe: "hear/model", roleSenseWatch: "watch/model",
				})
				if tc.job {
					config.JobBudget = &quotedJobBudget{liveBudgetStub{cap: 1}}
				}
			})
			dropFile(t, workspace, "shot.png", pngBytes(64))
			dropFile(t, workspace, "memo.mp3", mp3Bytes(64))
			dropFile(t, workspace, "clip.mp4", mp4Bytes(64))
			dropFile(t, workspace, "notes.txt", []byte("a free local read"))
			ctx := t.Context()
			if !tc.job {
				ctx = provider.WithQuoteBudget(ctx, &provider.QuoteBudget{ID: "approved-turn", USD: 1})
			}
			for _, call := range []struct{ tool, args string }{
				{"generate_image", `{"prompt":"A heron"}`},
				{"speak", `{"text":"Hello"}`},
				{"generate_music", `{"prompt":"A cello"}`},
				{"generate_video", `{"prompt":"A sunset"}`},
				{"read", `{"path":"shot.png"}`},
				{"read", `{"path":"memo.mp3"}`},
				{"read", `{"path":"clip.mp4"}`},
			} {
				text, failed, err := beltTool(t, agent, call.tool).Execute(ctx, json.RawMessage(call.args))
				if err != nil || !failed || !strings.Contains(text, "quote ceiling") {
					t.Errorf("%s %s = %q (tool error %v, Go error %v)", call.tool, call.args, text, failed, err)
				}
			}
			text, failed, err := beltTool(t, agent, "read").Execute(ctx, json.RawMessage(`{"path":"notes.txt"}`))
			if err != nil || failed || !strings.Contains(text, "a free local read") {
				t.Fatalf("free read = %q (tool error %v, Go error %v)", text, failed, err)
			}
			if media.speeches()+media.compositions()+media.films()+media.ear.count()+client.requests() != 0 {
				t.Fatal("quoted media escaped through a provider")
			}
		})
	}
}

func TestQuotedSideCallsSkipBackgroundMemoryNoticing(t *testing.T) {
	for _, tc := range []struct {
		name string
		job  bool
	}{
		{name: "explicit quote"},
		{name: "Factory job quote", job: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &reflexScript{}
			agent, _ := brainAgent(t, client, func(config *Config) {
				if tc.job {
					config.JobBudget = &quotedJobBudget{liveBudgetStub{cap: 1}}
				}
			})
			ctx := t.Context()
			if !tc.job {
				ctx = provider.WithQuoteBudget(ctx, &provider.QuoteBudget{ID: "approved-turn", USD: 1})
			}
			events, err := agent.Submit(ctx, "I prefer concise replies.")
			if err != nil {
				t.Fatal(err)
			}
			collect(t, events)
			settleMemory(agent)
			if notices, turns := client.counts(); notices != 0 || turns != 1 {
				t.Fatalf("quoted turn dispatched %d foreground calls and %d memory calls", turns, notices)
			}
		})
	}
}

func TestQuotedSideCallsKeepLocalDocumentParsing(t *testing.T) {
	parser := &scriptedParser{answers: map[provider.DocumentParseEngine]string{
		provider.DocumentParseNative: "paid document text",
	}}
	agent, workspace := newDocumentAgent(t, parser, nil, func(config *Config) {
		config.DocumentEngine = "auto"
		config.JobBudget = &quotedJobBudget{liveBudgetStub{cap: 1}}
	})
	dropFile(t, workspace, "shot.png", pngBytes(64))
	dropFile(t, workspace, "notes.pdf", onePageTextPDF("Section 4 begins here and runs for several honest lines of text"))
	tool := beltTool(t, agent, "read_document")

	text, failed, err := tool.Execute(t.Context(), json.RawMessage(`{"path":"notes.pdf"}`))
	if err != nil || failed || !strings.Contains(text, "Section 4 begins here") {
		t.Fatalf("local extraction = %q (tool error %v, Go error %v)", text, failed, err)
	}
	text, failed, err = tool.Execute(t.Context(), json.RawMessage(`{"path":"shot.png"}`))
	if err != nil || !failed || !strings.Contains(text, "quote ceiling") || len(parser.requests()) != 0 {
		t.Fatalf("paid extraction = %q (tool error %v, Go error %v, %d parser calls)", text, failed, err, len(parser.requests()))
	}
}

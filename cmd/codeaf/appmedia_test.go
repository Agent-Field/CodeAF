package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

func writePNG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	var buf = new(bytesBuffer)
	if err := png.Encode(buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.b, 0o644); err != nil {
		t.Fatal(err)
	}
	return buf.b
}

type bytesBuffer struct{ b []byte }

func (w *bytesBuffer) Write(p []byte) (int, error) { w.b = append(w.b, p...); return len(p), nil }

// MEDIA.LIST AND MEDIA.GET answer from the engine's own record: a generated
// file in the workspace and an attachment outside it are both sources, a source
// of another conversation is not found, an unknown id is not found, and a file
// that has gone keeps what was recorded.
func TestAppMediaListGetOwnershipAndMissing(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	sessionID, _, err := backend.mediaScope(agent.ID)
	if err != nil {
		t.Fatal(err)
	}

	generated := filepath.Join(agent.Workspace, "made.png")
	data := writePNG(t, generated, 40, 30)
	genID := session.RecordMedia(index, session.Artifact{Path: generated, Session: sessionID, Title: "made", Kind: "image", Created: time.Now()},
		session.GeneratedMedia(generated, data, "paint/model"))
	elsewhere := filepath.Join(t.TempDir(), "picked.png")
	writePNG(t, elsewhere, 8, 6)
	session.RecordAttachment(index, sessionID, elsewhere)
	session.RecordMedia(index, session.Artifact{Path: generated, Session: "someone-else", Title: "theirs", Kind: "image", Created: time.Now()},
		session.GeneratedMedia(generated, data, "m"))

	page, err := backend.ListMedia(agent.ID, "", 50)
	if err != nil || len(page.Sources) != 2 || page.Next != "" {
		t.Fatalf("list = %+v %v", page, err)
	}
	attached, made := page.Sources[0], page.Sources[1]
	if attached.Origin != "attachment" || attached.State != appwire.MediaAvailable || attached.Width == nil || *attached.Width != 8 {
		t.Fatalf("attachment = %+v", attached)
	}
	if made.ID != genID || made.Origin != "generated" || made.State != appwire.MediaAvailable || made.Model != "paint/model" ||
		made.RequestedModel != "paint/model" || made.Charge != "unknown" || made.CostUSD != nil || made.Version == "" || made.Bytes == nil || *made.Bytes != int64(len(data)) {
		t.Fatalf("generated = %+v", made)
	}

	got, err := backend.GetMedia(agent.ID, genID)
	if err != nil || got.ID != genID || got.Path != made.Path {
		t.Fatalf("get = %+v %v", got, err)
	}
	var wire *appwire.Error
	if _, err := backend.GetMedia(agent.ID, session.NewMediaID()); !errors.As(err, &wire) || wire.Code != appwire.CodeNotFound {
		t.Fatalf("unknown id answered %v", err)
	}
	if _, err := backend.GetMedia(agent.ID, "/etc/passwd"); !errors.As(err, &wire) || wire.Code != appwire.CodeNotFound {
		t.Fatalf("a path as an id answered %v", err)
	}
	if _, err := backend.ListMedia(agent.ID, "garbage", 5); !errors.As(err, &wire) || wire.Code != appwire.CodeBadParams {
		t.Fatalf("garbage cursor answered %v", err)
	}
	if _, err := backend.ListMedia("no-such-agent", "", 5); err == nil {
		t.Fatal("an unknown agent listed media")
	}

	// Gone: the record stays, nothing is guessed from the file.
	if err := os.Remove(generated); err != nil {
		t.Fatal(err)
	}
	gone, err := backend.GetMedia(agent.ID, genID)
	if err != nil || gone.State != appwire.MediaMissing || gone.Bytes == nil || *gone.Bytes != int64(len(data)) ||
		gone.LiveBytes != nil || gone.LiveVersion != "" || gone.Width == nil || *gone.Width != 40 || gone.Version != made.Version {
		t.Fatalf("missing = %+v %v", gone, err)
	}
}

// A legacy image row (no recorded size) is probed on get only, and says so.
func TestAppMediaLegacyImageIsProbedOnGetOnly(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	sessionID, _, _ := backend.mediaScope(agent.ID)
	path := filepath.Join(agent.Workspace, "old.png")
	writePNG(t, path, 12, 7)
	session.RecordArtifact(index, session.Artifact{Path: path, Session: sessionID, Title: "old", Kind: "image", Created: time.Now()})
	page, err := backend.ListMedia(agent.ID, "", 5)
	if err != nil || len(page.Sources) != 1 {
		t.Fatalf("list = %+v %v", page, err)
	}
	listed := page.Sources[0]
	if listed.Recorded || listed.Width != nil || listed.Bytes != nil || listed.Version != "" || listed.LiveBytes == nil {
		t.Fatalf("legacy listed = %+v", listed)
	}
	got, _ := backend.GetMedia(agent.ID, listed.ID)
	if got.Width == nil || *got.Width != 12 || !got.Probed || got.Bytes != nil {
		t.Fatalf("legacy get = %+v", got)
	}
}

// A file attached to a SENT message becomes a source (origin attachment); a
// non-media file and a message never sent do not.
func TestAppSendNotesAttachedMediaAsSources(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	picture := filepath.Join(agent.Workspace, "shot.png")
	writePNG(t, picture, 5, 4)
	notes := filepath.Join(agent.Workspace, "notes.txt")
	if err := os.WriteFile(notes, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	staged := func(path string) string {
		a, err := backend.AddAttachment(agent.ID, appwire.Attachment{Kind: appwire.AttachFile, Path: path}, "")
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	pic, txt := staged("shot.png"), staged("notes.txt")
	if page, _ := backend.ListMedia(agent.ID, "", 10); len(page.Sources) != 0 {
		t.Fatalf("a staged, unsent attachment is already a source: %+v", page.Sources)
	}
	if _, err := backend.SendWith(agent.ID, "look", "m-1", []string{pic, txt}); err != nil {
		t.Fatal(err)
	}
	page, err := backend.ListMedia(agent.ID, "", 10)
	if err != nil || len(page.Sources) != 1 || page.Sources[0].Origin != "attachment" || page.Sources[0].Kind != "image" ||
		page.Sources[0].Width == nil || *page.Sources[0].Width != 5 {
		t.Fatalf("sources = %+v %v", page.Sources, err)
	}
}

// A hundred sources each carrying 32 KiB of text that JSON escapes to six times
// its size never make one reply past the bound: pages end early, the cursor
// resumes exactly where the page stopped, and every source arrives once.
func TestAppMediaPagesStayUnderTheReplyBound(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	sessionID, _, _ := backend.mediaScope(agent.ID)
	path := filepath.Join(agent.Workspace, "p.png")
	data := writePNG(t, path, 2, 2)
	said := strings.Repeat("<", 32<<10)
	var want []string
	for i := 0; i < 100; i++ {
		want = append(want, session.RecordMedia(index, session.Artifact{Path: path, Session: sessionID, Title: "t", Kind: "audio", Created: time.Now()},
			session.GeneratedMedia(path, data, "m").WithSaid(said)))
	}
	var got []string
	cursor, pages := "", 0
	for {
		page, err := backend.ListMedia(agent.ID, cursor, appwire.MediaPageMax)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(page)
		if err != nil || len(raw) > appwire.MediaReplyBudget {
			t.Fatalf("a page of %d bytes (%v) passes the %d reply bound", len(raw), err, appwire.MediaReplyBudget)
		}
		for _, s := range page.Sources {
			got = append(got, s.ID)
		}
		pages++
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	if pages < 4 || len(got) != 100 {
		t.Fatalf("%d pages, %d sources", pages, len(got))
	}
	for i, id := range got {
		if id != want[99-i] {
			t.Fatalf("source %d repeated or out of order", i)
		}
	}
}

// A document the agent read is a source of kind document: media.get returns the
// full words verbatim, the parser's page count and a known-false text layer,
// and a document whose parser reported nothing carries neither field.
func TestAppMediaGetReturnsDocumentEvidenceFacts(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	sessionID, _, err := backend.mediaScope(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(agent.Workspace, "contract.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4 stand-in"), 0o644); err != nil {
		t.Fatal(err)
	}
	words := strings.Repeat("The parties agree to the terms set out below. ", 40)
	layer := false
	scan := session.RecordMedia(index, session.Artifact{Path: pdf, Session: sessionID, Title: "contract.pdf", Kind: "document", Created: time.Now()},
		session.MediaFact{Origin: session.MediaEvidence, MIME: "application/pdf", Verb: session.EvidenceRead, Saw: words,
			SeenBy: "vendor/reader", Working: "chat/model", PageCount: 14, TextLayer: &layer})
	billed := session.RecordMedia(index, session.Artifact{Path: pdf, Session: sessionID, Title: "contract.pdf", Kind: "document", Created: time.Now()},
		session.MediaFact{Origin: session.MediaEvidence, MIME: "application/pdf", Verb: session.EvidenceRead, Saw: "billed words"})
	// Another deliverable that merely has the kind "document" is not a source.
	session.RecordArtifact(index, session.Artifact{Path: pdf, Session: sessionID, Title: "export", Kind: "document", Created: time.Now()})

	page, err := backend.ListMedia(agent.ID, "", 50)
	if err != nil || len(page.Sources) != 2 {
		t.Fatalf("list = %+v %v", page, err)
	}
	got, err := backend.GetMedia(agent.ID, scan)
	if err != nil || got.Kind != "document" || got.Origin != "evidence" || got.Verb != "read" || got.Saw != words ||
		got.SeenBy != "vendor/reader" || got.WorkingModel != "chat/model" || got.PageCount == nil || *got.PageCount != 14 ||
		got.TextLayer == nil || *got.TextLayer || got.State != appwire.MediaAvailable || got.Charge != "unknown" {
		t.Fatalf("get = %+v %v", got, err)
	}
	thin, err := backend.GetMedia(agent.ID, billed)
	if err != nil || thin.PageCount != nil || thin.TextLayer != nil || thin.Saw != "billed words" {
		t.Fatalf("unreported facts reached the wire: %+v %v", thin, err)
	}
	if raw, _ := json.Marshal(thin); strings.Contains(string(raw), "page_count") || strings.Contains(string(raw), "text_layer") {
		t.Fatalf("serialized %s", raw)
	}
}

func TestAppMediaProjectsOneBatchChargeWithoutDividingIt(t *testing.T) {
	cost := 0.17
	row := session.MediaRow{Kind: "image", Recorded: true, Fact: session.MediaFact{ID: "s", Batch: "bat_actual", VariantIndex: 2, Returned: 3, Requested: 4, Charge: session.MediaCharged, CostScope: session.MediaCostScopeCall, CallCostUSD: &cost}}
	got := appMediaSource(row, session.MediaLive{}, false)
	if got.Batch != "bat_actual" || got.VariantIndex != 2 || got.ReturnedCount != 3 || got.RequestedCount == nil || *got.RequestedCount != 4 || got.CallCostUSD == nil || *got.CallCostUSD != cost || got.CostUSD != nil {
		t.Fatalf("wrong batch projection: %+v", got)
	}
}

// A first-message attachment is indexed only after the actual conversation
// accepts it, just like a later send. The persisted index survives reopen.
func TestAppFirstMessageNotesAttachedMediaAsSources(t *testing.T) {
	root := resolvedTempDir(t)
	_, workspace := wakeEnvironment(t, root)
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	picture := filepath.Join(workspace, "first.png")
	writePNG(t, picture, 9, 6)
	rec := newAppRecorder()
	backend := newAppBackend(rec, appOpenInProcess)
	t.Cleanup(func() { _ = backend.Close() })
	agent, err := backend.CreateAgent(appwire.CreateAsk{Workspace: workspace, Text: "acknowledge", Attachments: []appwire.AttachSource{{Kind: appwire.AttachFile, Path: picture}}})
	if err != nil {
		t.Fatal(err)
	}
	rec.waitFor(t, 30*time.Second, appTurnDone)
	page, err := backend.ListMedia(agent.ID, "", 10)
	if err != nil || len(page.Sources) != 1 || page.Sources[0].Origin != "attachment" || page.Sources[0].Path != picture || page.Sources[0].Width == nil || *page.Sources[0].Width != 9 {
		t.Fatalf("first sources = %+v %v", page, err)
	}
	sourceID := page.Sources[0].ID
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := newAppBackend(newAppRecorder(), appOpenInProcess)
	defer reopened.Close()
	page, err = reopened.ListMedia(agent.ID, "", 10)
	if err != nil || len(page.Sources) != 1 || page.Sources[0].ID != sourceID {
		t.Fatalf("reopened sources = %+v %v", page, err)
	}
}

func TestAppAcceptedAttachmentRetryDoesNotDuplicateSource(t *testing.T) {
	conv := &fakeConversation{script: []session.Event{{Kind: session.EventTurnDone}}}
	backend, rec, agent := workBackend(t, conv)
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	picture := filepath.Join(agent.Workspace, "retry.png")
	writePNG(t, picture, 4, 3)
	attach, err := backend.AddAttachment(agent.ID, appwire.Attachment{Kind: appwire.AttachFile, Path: picture}, "")
	if err != nil {
		t.Fatal(err)
	}
	turn, shown, err := backend.sendMessage(agent.ID, appwire.AgentMessage{Text: "look", Attachments: []string{attach.ID}})
	if err != nil {
		t.Fatal(err)
	}
	appTurnDoneFor(t, rec, turn)
	a := backend.agent(agent.ID)
	backend.locked(func() { a.failed = "look"; a.failedShown = shown })
	turn, err = backend.Retry(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	appTurnDoneFor(t, rec, turn)
	page, err := backend.ListMedia(agent.ID, "", 10)
	if err != nil || len(page.Sources) != 1 {
		t.Fatalf("retried sources = %+v %v", page, err)
	}
}

func TestMediaGetEmitsOnlyCompleteRecordedProvenance(t *testing.T) {
	backend, _, agent := workBackend(t, &fakeConversation{})
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	id, _, err := backend.mediaScope(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		step, wantTask, wantStep string
	}{
		{"provider-call", "task-chat:31", "provider-call"},
		{"", "", ""},
	} {
		file := filepath.Join(agent.Workspace, "picture-"+tc.step+".png")
		fact := session.GeneratedMedia(file, writePNG(t, file, 1, 1), "model")
		raw, err := json.Marshal(fact)
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw[:len(raw)-1], []byte(`,"task_id":"task-chat:31","step_id":"`+tc.step+`"}`)...)
		if err := json.Unmarshal(raw, &fact); err != nil {
			t.Fatal(err)
		}
		source := session.RecordMedia(index, session.Artifact{Path: file, Session: id, Title: "picture", Kind: "image", Created: time.Now()}, fact)
		got, err := appwire.Call(backend, "media.get", json.RawMessage(`{"agent":"`+agent.ID+`","source":"`+source+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Source struct {
				Task string `json:"task_id"`
				Step string `json:"step_id"`
			}
		}
		if err := json.Unmarshal(encoded, &out); err != nil {
			t.Fatal(err)
		}
		if out.Source.Task != tc.wantTask || out.Source.Step != tc.wantStep {
			t.Fatalf("provenance = %s", encoded)
		}
	}
}

func TestMediaSourceReadsTaskAndStepLabelsInItsConversation(t *testing.T) {
	conv := &fakeConversation{appTasks: []session.AppTaskView{{
		ID: "31", Title: "Review launch", Step: 4, Steps: []session.AppTaskStep{
			{Call: "first", Target: "Read brief"}, {Call: "cover", Target: "Live cover"},
			{Call: "third", Tool: "read", Target: "Check artwork"}, {Call: "last", Target: "Publish"},
		},
	}}}
	conv.mediaTask = &conv.appTasks[0]
	conv.appTasks = []session.AppTaskView{{ID: "31", Title: "Foreign journal"}}
	backend, _, agent := workBackend(t, conv)
	index := filepath.Join(t.TempDir(), "artifacts.jsonl")
	old := appMediaIndex
	appMediaIndex = func() string { return index }
	t.Cleanup(func() { appMediaIndex = old })
	backend.agents[agent.ID].transcript = filepath.Join(t.TempDir(), "transcript.jsonl")
	id, _, err := backend.mediaScope(agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	dir := session.DirOf(backend.agents[agent.ID].transcript)
	place := session.Place{Dir: dir, Owned: true}
	journals := place.NodeJournals()
	if err := os.MkdirAll(journals, 0o700); err != nil {
		t.Fatal(err)
	}
	journal := filepath.Join(journals, "run_31.jsonl")
	kept := `{"type":"message","role":"assistant","toolCalls":[{"id":"first","type":"function","function":{"name":"bash","arguments":"{\"command\": \"Read brief\"}"}},{"id":"cover","type":"function","function":{"name":"bash","arguments":"{\"command\": \"Draft cover\"}"}}]}
{"type":"message","role":"tool","toolCallId":"first","content":"read"}
{"type":"message","role":"tool","toolCallId":"cover","content":"finished"}
`
	compaction := `{"type":"compaction","stubbed":3,"window":3}` + "\n"
	if err := os.WriteFile(journal, []byte(kept+compaction+kept), 0o600); err != nil {
		t.Fatal(err)
	}
	checkpoint := []byte(`{"type":"tasks","version":1,"seq":31,"nodes":[{"id":31,"title":"Review launch","brief":"Brief","acceptance":"Done","state":"running","journal":"run_31.jsonl"}]}`)
	if err := os.WriteFile(place.Tasks(), checkpoint, 0o600); err != nil {
		t.Fatal(err)
	}
	if page := session.ReadTaskMediaPages(context.Background(), place.Transcript())(31); !page.StepsKnown || len(page.Steps) != 2 {
		t.Fatalf("owned journal fixture did not supply two steps: %+v, journal: %+v", page, session.ReadTranscript(journal))
	}
	file := filepath.Join(agent.Workspace, "cover.png")
	fact := session.GeneratedMedia(file, writePNG(t, file, 1, 1), "model")
	fact.TaskID, fact.StepID = id+":31", "cover"
	source := session.RecordMedia(index, session.Artifact{Path: file, Session: id, Title: "Cover", Kind: "image", Created: time.Now()}, fact)
	liveFile := filepath.Join(agent.Workspace, "check.png")
	liveFact := session.GeneratedMedia(liveFile, writePNG(t, liveFile, 1, 1), "model")
	liveFact.TaskID, liveFact.StepID = id+":31", "third"
	liveID := session.RecordMedia(index, session.Artifact{Path: liveFile, Session: id, Title: "Check", Kind: "image", Created: time.Now()}, liveFact)
	foreignFile := filepath.Join(agent.Workspace, "foreign.png")
	foreign := session.GeneratedMedia(foreignFile, writePNG(t, foreignFile, 1, 1), "model")
	foreign.TaskID, foreign.StepID = "another-chat:31", "cover"
	foreignID := session.RecordMedia(index, session.Artifact{Path: foreignFile, Session: id, Title: "Foreign", Kind: "image", Created: time.Now()}, foreign)

	if source == "" || foreignID == "" || liveID == "" {
		t.Fatal("fixture media was not recorded")
	}
	for _, name := range []string{place.Tasks(), filepath.Join(filepath.Dir(place.Tasks()), ".deleted-tasks.json")} {
		t.Run("oversized-"+filepath.Base(name), func(t *testing.T) {
			original, err := os.ReadFile(name)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			raw := append(original, strings.Repeat(" ", 5<<20)...)
			if original == nil {
				raw = append(raw, '{', '}')
			}
			if err := os.WriteFile(name, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if original == nil {
					_ = os.Remove(name)
				} else {
					_ = os.WriteFile(name, original, 0o600)
				}
			}()
			got, err := backend.GetMedia(agent.ID, source)
			if err != nil || got.ID != source || got.TaskTitle != "" || got.StepTitle != "" || got.StepOrdinal != 0 || got.StepCount != 0 {
				t.Fatalf("oversized task data must return media without labels: %+v, %v", got, err)
			}
		})
	}

	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	enrich, release := backend.mediaTaskProvenance(expired, agent.ID, id)
	defer release()
	fallback := appwire.MediaSource{ID: source, TaskID: fact.TaskID, StepID: fact.StepID}
	enrich(&fallback)
	if fallback.ID != source || fallback.TaskTitle != "" || fallback.StepTitle != "" || fallback.StepOrdinal != 0 || fallback.StepCount != 0 {
		t.Fatalf("expired enrichment budget changed media: %+v", fallback)
	}

	for _, method := range []string{"media.list", "media.get"} {
		for _, row := range []struct {
			id         string
			wantLabels bool
		}{{source, true}, {liveID, true}, {foreignID, false}} {
			params, _ := json.Marshal(map[string]string{"agent": agent.ID, "source": row.id})
			if method == "media.list" {
				params, _ = json.Marshal(map[string]string{"agent": agent.ID})
			}
			reply, err := appwire.Call(backend, method, params)
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(reply)
			type labels struct {
				ID      string `json:"id"`
				Task    string `json:"task_title"`
				Step    string `json:"step_title"`
				Ordinal int    `json:"step_ordinal"`
				Count   int    `json:"step_count"`
			}
			var result struct {
				Source  labels   `json:"source"`
				Sources []labels `json:"sources"`
			}
			if err := json.Unmarshal(raw, &result); err != nil {
				t.Fatal(err)
			}
			got := result.Source
			for _, candidate := range result.Sources {
				if candidate.ID == row.id {
					got = candidate
				}
			}
			want := labels{ID: row.id}
			if row.wantLabels {
				want = labels{row.id, "Review launch", "Run command", 2, 2}
				if row.id == liveID {
					want = labels{row.id, "Review launch", "Read", 0, 0}
				}
			}
			if got != want {
				t.Errorf("%s source = %+v, want %+v", method, got, want)
			}
		}
	}
}

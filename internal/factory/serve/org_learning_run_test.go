package serve

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/modelsource"
)

// Whole documents pack into chunks; only a document longer than a chunk is
// split, and never past the most calls a run makes.
func TestOrgLearnChunkKeepsDocumentsWhole(t *testing.T) {
	small := strings.Repeat("a", factory.OrgLearnChunkBytes/2)
	chunks, total := orgLearnChunk([]string{small, small, small})
	if len(chunks) != 2 || total != 3*len(small) {
		t.Fatalf("chunks %d total %d", len(chunks), total)
	}
	huge := strings.Repeat("b", factory.OrgLearnChunkBytes*(factory.OrgLearnMaxCalls+3))
	if chunks, _ = orgLearnChunk([]string{huge}); len(chunks) != factory.OrgLearnMaxCalls {
		t.Fatalf("a run must stop at %d calls, got %d", factory.OrgLearnMaxCalls, len(chunks))
	}
}

// The operator prices a learning pass, approves it with a cap, and the run
// writes held pages only the operator sees. A member cannot quote or run,
// and a run never makes a call that could pass its cap.
func TestOrgLearningRunIsQuotedCappedAndHeld(t *testing.T) {
	o := newWSOrg(t)
	folder := "1AbCdEfGhIjKlMnOp"
	o.h.config.AfiSources = AfiSourceConfig{
		Key: strings.Repeat("ab", 32), GoogleID: "example", GoogleSecret: "fixture-app",
		HTTPClient: &http.Client{Transport: githubTransport(func(r *http.Request) (*http.Response, error) {
			text := `{"files":[{"id":"doc000000001","name":"Runbook","mimeType":"text/plain"},{"id":"doc000000002","name":"Deploys","mimeType":"text/plain"}]}`
			if strings.HasPrefix(r.URL.Path, "/drive/v3/files/doc") {
				text = strings.Repeat("Retry webhooks for 72 hours. ", factory.OrgLearnChunkBytes/40)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
		})},
	}
	cfg, _ := o.h.afiOAuthConfig(orgDriveSource)
	if _, err := o.h.saveAfiGrant("owner", orgDriveSource, "", 0, &store.AfiSourceToken{Access: "fixture-private"}, cfg.Scopes); err != nil {
		t.Fatal(err)
	}
	if _, err := o.st.SetOrgKey(modelsource.DefaultID, "fixture", "owner", ""); err != nil {
		t.Fatal(err)
	}
	if err := o.st.SetOrgLearning(factory.OrgLearning{On: true, Sources: []string{"drive"}, DriveFolder: folder, DriveBy: "owner", SetBy: "owner", SetAt: o.now}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	o.h.config.AfiBriefModel = func() string { return "deepseek/deepseek-v4.1-flash" }
	o.h.config.AfiBriefPrice = func(context.Context, string, string) (factory.AfiPrice, error) {
		return factory.AfiPrice{Prompt: 0.1, Completion: 0.4}, nil
	}
	o.h.config.OrgLearnRun = func(_ context.Context, key, model, input string, price factory.AfiPrice) (string, float64, error) {
		calls.Add(1)
		if key != "fixture" || price.QuoteID == "" || !strings.Contains(input, "Retry webhooks") {
			t.Error("call not held to the approved quote")
		}
		return `{"pages":[{"title":"Webhook retries","body":"Retry for 72 hours."}]}`, price.RunUSD / 2, nil
	}
	o.do(t, "abir", "POST", "/v1/library/learning/quote", -1, struct{}{}, http.StatusForbidden, nil)
	var quote api.OrgLearningQuote
	o.do(t, "owner", "POST", "/v1/library/learning/quote", -1, struct{}{}, http.StatusOK, &quote)
	if quote.Calls != 2 || !quote.Estimate || !(quote.TotalUSD > 0) || quote.Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("quote = %+v", quote)
	}
	o.do(t, "abir", "POST", "/v1/library/learning/run", -1, api.OrgLearningRunStart{Quote: quote.ID, CapUSD: 1}, http.StatusForbidden, nil)
	o.do(t, "owner", "POST", "/v1/library/learning/run", -1, api.OrgLearningRunStart{Quote: quote.ID, CapUSD: quote.CallUSD / 2}, http.StatusUnprocessableEntity, nil)
	// A cap covering one call makes one call.
	var run api.OrgLearningRun
	o.do(t, "owner", "POST", "/v1/library/learning/run", -1, api.OrgLearningRunStart{Quote: quote.ID, CapUSD: quote.CallUSD * 1.2}, http.StatusAccepted, &run)
	var after api.OrgLearning
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		o.do(t, "owner", "GET", "/v1/library/learning", -1, nil, http.StatusOK, &after)
		if after.Run != nil && after.Run.State != factory.OrgLearnRunning {
			break
		}
	}
	if after.Run == nil || after.Run.State != factory.OrgLearnStopped || after.Run.Reason != "cap_reached" || calls.Load() != 1 || after.Run.Pages != 1 {
		t.Fatalf("run = %+v calls=%d", after.Run, calls.Load())
	}
	// The quote was spent by the approval.
	o.do(t, "owner", "POST", "/v1/library/learning/run", -1, api.OrgLearningRunStart{Quote: quote.ID, CapUSD: 1}, http.StatusConflict, nil)
	var owner, member api.OrgLibraryList
	o.do(t, "owner", "GET", "/v1/library", -1, nil, http.StatusOK, &owner)
	o.do(t, "abir", "GET", "/v1/library", -1, nil, http.StatusOK, &member)
	if len(owner.Pages) != 1 || !owner.Pages[0].ReviewPending || len(member.Pages) != 0 {
		t.Fatalf("held page: owner %+v member %+v", owner.Pages, member.Pages)
	}
}

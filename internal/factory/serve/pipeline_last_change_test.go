package serve

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const lastChangePath = "/v1/repos/acme/api/pipeline/last-change"

func readLastChange(t *testing.T, h *Handler) api.PipelineLastChange {
	t.Helper()
	w := sourceRequest(h, "", "GET", lastChangePath)
	var out api.PipelineLastChange
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return out
}

func TestPipelineLastChangeIsTheNewestCommitOfThePipelineFile(t *testing.T) {
	g := newPRGitHub(t)
	g.body["history"] = `[{"sha":"` + strings.ToUpper(prTip) + `","commit":{"author":{"name":"Ada\nLovelace","date":"2026-11-30T09:15:00+02:00"}},"author":{"login":"ada"}}]`
	out := readLastChange(t, soloPR(t, g, factory.Seam{}))
	if out.State != api.PipelineEditFile || out.SHA != prTip || out.By != "ada" || out.ByName != "Ada Lovelace" ||
		out.At == nil || out.At.Format("2006-01-02T15:04Z07:00") != "2026-11-30T07:15Z" || out.Repo != "acme/api" || out.Path != factory.PipelineFile {
		t.Fatalf("%+v", out)
	}
	if len(g.calls) != 1 || g.calls[0] != "GET /repos/acme/api/commits" || len(g.writes()) != 0 {
		t.Fatalf("one read, nothing written: %v %v", g.calls, g.writes())
	}
}

func TestPipelineLastChangeOfAFileNeverCommittedIsMissing(t *testing.T) {
	g := newPRGitHub(t)
	out := readLastChange(t, soloPR(t, g, factory.Seam{}))
	if out.State != api.PipelineEditMissing || out.SHA != "" || out.By != "" || out.At != nil {
		t.Fatalf("%+v", out)
	}
}

func TestPipelineLastChangeRefusesAQueryAndAnUnreadableHistory(t *testing.T) {
	g := newPRGitHub(t)
	if w := sourceRequest(soloPR(t, g, factory.Seam{}), "", "GET", lastChangePath+"?ref=main"); w.Code != 422 || len(g.calls) != 0 {
		t.Fatalf("%d %s %v", w.Code, w.Body, g.calls)
	}
	g = newPRGitHub(t)
	g.body["history"] = `[{"sha":"nope","commit":{"author":{"name":"x","date":"2026-11-30T09:15:00Z"}}}]`
	if w := sourceRequest(soloPR(t, g, factory.Seam{}), "", "GET", lastChangePath); w.Code != 502 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

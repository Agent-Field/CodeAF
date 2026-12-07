package serve

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// ── SET UP BEFORE YOU ──────────────────────────────────────────────────────
//
// GET /v1/org/setup-feed?since=<RFC3339> reads the organization's record
// (org_record.go) for the things people set up: teams made, projects started,
// agents added to a project (its crew), Library pages written, the factory's
// rules, routing, spending (the organization's monthly cap among them) and
// go-aheads changed, pipelines added to the pipeline library, and the
// organization itself set up, named and described. It answers the newest 20 lines, newest first, one line
// per person, kind and thing, counted. since defaults to 30 days back.
//
// IT IS THE RECORD'S OWN READ, NARROWED: the same readers as GET /v1/activity
// and the same filters, so a change to a workstream the caller may not see is
// never in it. Names are read now; a team, project or Library page since
// removed is left out.

// setupFeedMost is the most lines one read answers.
const setupFeedMost = 20

// setupFeedWindow is how far back the feed reads when since is absent.
const setupFeedWindow = 30 * 24 * time.Hour

func (h *Handler) orgSetupFeedRoutes() {
	h.read("/v1/org/setup-feed", h.orgSetupFeed)
}

func (h *Handler) orgSetupFeed(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, h.config.Record != nil && h.config.Store != nil) {
		return
	}
	since := h.clock().Add(-setupFeedWindow)
	if words := r.URL.Query().Get("since"); words != "" {
		var err error
		if since, err = time.Parse(time.RFC3339Nano, words); err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "since must be an RFC3339 timestamp")
			return
		}
	}
	all, err := h.config.Record.Since(r.Context(), since)
	if h.failed(w, err) {
		return
	}
	events := all[:0:0]
	for _, e := range all {
		if e.Job == 0 && record.IsOrgKind(e.Kind) {
			events = append(events, e)
		}
	}
	events = h.recordsForViewer(r, h.orgRecordVisible(r, events))
	if h.authFailed(w, r) {
		return
	}
	names, err := h.setupNames()
	if h.failed(w, err) {
		return
	}
	h.write(w, http.StatusOK, api.OrgSetupFeed{Items: setupFeedItems(events, names, setupFeedMost)})
}

// setupNames are the things that stand now, by id.
type setupNames struct {
	teams       map[string]string
	workstreams map[string]string
	library     map[string]bool
}

func (h *Handler) setupNames() (setupNames, error) {
	out := setupNames{teams: map[string]string{}, workstreams: map[string]string{}, library: map[string]bool{}}
	teams, err := h.config.Store.Teams()
	if err != nil {
		return out, err
	}
	for _, t := range teams {
		out.teams[t.ID] = t.Name
	}
	all, err := h.config.Store.Workstreams()
	if err != nil {
		return out, err
	}
	for id, ws := range all {
		out.workstreams[id] = ws.Name
	}
	lib, err := h.config.Store.OrgLibrary()
	if err != nil {
		return out, err
	}
	for id := range lib {
		out.library[id] = true
	}
	return out, nil
}

// orgSetupVerbs are the settings changes that set the organization itself
// up; a model key or a bot's settings are not set-up lines.
var orgSetupVerbs = map[string]bool{"set the organization up": true, "set the organization up by hand": true,
	"named the organization": true, "described the organization": true}

// setupLine is one feed line before its words are written.
type setupLine struct {
	item api.OrgSetupItem
	verb string
}

// setupFeedItems turns organization changes, oldest first, into at most
// most feed lines, newest first.
func setupFeedItems(events []record.Event, names setupNames, most int) []api.OrgSetupItem {
	type key struct{ by, kind, subject, verb string }
	at := map[key]int{}
	var lines []setupLine
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		line, n, ok := setupEntry(e, names)
		if !ok {
			continue
		}
		k := key{e.Handle, line.item.Kind, line.item.SubjectID, line.verb}
		if j, seen := at[k]; seen {
			lines[j].item.Count += n
			continue
		}
		line.item.By, line.item.At, line.item.Count = e.Handle, e.At, n
		at[k] = len(lines)
		lines = append(lines, line)
	}
	out := []api.OrgSetupItem{}
	for _, line := range lines {
		if len(out) == most {
			break
		}
		line.item.Words = setupWords(line)
		out = append(out, line.item)
	}
	return out
}

// setupEntry is the feed line one change belongs to and how many things it
// set up, or false when it set nothing up that still stands.
func setupEntry(e record.Event, names setupNames) (setupLine, int, bool) {
	line := func(kind, id, name, verb string) setupLine {
		return setupLine{item: api.OrgSetupItem{Kind: kind, SubjectID: id, SubjectName: name}, verb: verb}
	}
	switch e.Kind {
	case record.TeamChanged:
		id, _ := strings.CutPrefix(e.Object, orgObjectTeam)
		if name, ok := names.teams[id]; ok && e.Verb == "created team" {
			return line("team", id, name, e.Verb), 1, true
		}
	case record.WorkstreamChanged:
		id, _ := strings.CutPrefix(e.Object, orgObjectWorkstream)
		name, ok := names.workstreams[id]
		switch {
		case !ok:
		case e.Verb == "created workstream" || e.Verb == "imported workstream":
			return line("project", id, name, "started"), 1, true
		case e.Verb == "added agent":
			return line("crew", id, name, e.Verb), 1, true
		}
	case record.LibraryChanged:
		id, _ := strings.CutPrefix(e.Object, orgObjectLibrary)
		if names.library[id] && e.Verb == "added library page" {
			return line("library", "library", "Library", e.Verb), 1, true
		}
	case record.RulesChanged, record.RoutesChanged, record.SpendingChanged, record.OrgPolicyChanged:
		if e.Object == orgObjectFactory {
			return line("rule", "factory", "Factory rules", e.Verb), 1, true
		}
	case record.SettingsChanged:
		if e.Object == orgObjectFactory && orgSetupVerbs[e.Verb] {
			return line("organization", "factory", "Organization", e.Verb), 1, true
		}
	case record.PolicyChanged:
		group, _ := strings.CutPrefix(e.Object, orgObjectPolicy)
		if name, ok := names.workstreams[group]; ok {
			return line("rule", group, name, e.Verb), 1, true
		}
		if name, ok := names.teams[group]; ok {
			return line("rule", group, name, e.Verb), 1, true
		}
	case record.PipelinesChanged:
		if n := pipelinesAdded(e.Detail); n > 0 {
			return line("pipeline", "pipeline-library", "Pipeline library", e.Verb), n, true
		}
	}
	return setupLine{}, 0, false
}

// pipelinesAdded counts the names after "added " in a pipelines_changed
// detail (pipelineChangeDetail).
func pipelinesAdded(detail string) int {
	for _, part := range strings.Split(detail, "; ") {
		if names, ok := strings.CutPrefix(part, "added "); ok && names != "" {
			return len(strings.Split(names, ", "))
		}
	}
	return 0
}

// setupWords says what a line's person did, without naming them.
func setupWords(l setupLine) string {
	it := l.item
	switch it.Kind {
	case "team":
		return "made the " + it.SubjectName + " team"
	case "project":
		return "started " + it.SubjectName
	case "crew":
		return "added " + counted(it.Count, "agent") + " to " + it.SubjectName
	case "library":
		return "wrote " + counted(it.Count, "Library page")
	case "pipeline":
		return "added " + counted(it.Count, "pipeline")
	case "rule":
		if it.SubjectID != "factory" {
			return l.verb + " on " + it.SubjectName
		}
	}
	return l.verb
}

// counted is "1 page" or "3 pages".
func counted(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}

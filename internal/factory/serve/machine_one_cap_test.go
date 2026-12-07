package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// oneCapRig is a solo factory whose one computer registers under
// factory.LocalRunnerHandle before GitHub is linked and under the person's
// login after, as the runner on this Mac does.
type oneCapRig struct {
	*peopleV2Fixture
	login *string
}

const oneCapMachine = "76:b0:31:d6:e0:54"

func oneCapSetup(t *testing.T) oneCapRig {
	t.Helper()
	f := peopleV2Setup(t, api.FactorySolo)
	f.h.config.OperatorLogin = ""
	login := ""
	f.h.seam.GitHub = func(context.Context) (factory.GitHubLink, error) { return factory.GitHubLink{Login: login}, nil }
	return oneCapRig{peopleV2Fixture: f, login: &login}
}

// call is a request from this computer to h.
func (c oneCapRig) call(h *Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr, r.Host = "127.0.0.1:1234", "localhost"
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// attach registers this computer under the current login, asking for slots.
func (c oneCapRig) attach(t *testing.T, slots int) api.WorkerAttached {
	t.Helper()
	body, _ := json.Marshal(api.WorkerAttach{Name: oneCapMachine, Machine: oneCapMachine, Kind: api.RunnerThisMac, Slots: slots, TakesUnassigned: map[string]bool{lease.EveryRepo: true}})
	w := c.call(c.h, "POST", "/v1/workers/attach", c.cfg.AccessToken, string(body))
	var attached api.WorkerAttached
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &attached) != nil {
		t.Fatalf("attach: HTTP %d %s", w.Code, w.Body)
	}
	return attached
}

// queue adds one unassigned queued job.
func (c oneCapRig) queue(t *testing.T) {
	t.Helper()
	if _, err := c.st.Create(factory.Item{Title: "tidy", Repo: "owner/repo", State: factory.StateQueued,
		Stages: []factory.Stage{{Name: "proof", Kind: factory.StageChat, On: true, Until: factory.UntilDone}}}); err != nil {
		t.Fatal(err)
	}
}

// pull is the HTTP status of one pull by credential.
func (c oneCapRig) pull(h *Handler, credential string) int {
	return c.call(h, "GET", "/v1/workers/pull", credential, "").Code
}

// ONE COMPUTER HAS ONE CAP. The computer saved one slot under
// its name from before GitHub and is running a job there. Its person's login
// attaches the same computer asking for four. The saved number wins under
// every name, so the attach is told one and the new name takes no second job.
func TestALaterAliasWithMoreSlotsCannotExceedTheMachinesCap(t *testing.T) {
	c := oneCapSetup(t)
	first := c.attach(t, 1)
	c.queue(t)
	if got := c.pull(c.h, first.Credential); got != http.StatusOK {
		t.Fatalf("the first name's pull: HTTP %d; want a job", got)
	}
	*c.login = "santosh"
	later := c.attach(t, 4)
	if later.Slots != 1 {
		t.Fatalf("a later name of this computer was told %d slots; want the saved 1", later.Slots)
	}
	c.queue(t)
	if got := c.pull(c.h, later.Credential); got != http.StatusNoContent {
		t.Fatalf("the later name pulled with HTTP %d while the computer's one slot is in use; want 204", got)
	}
}

// A registry saved by an older factory can hold two names of one computer
// with different numbers. A pull counts the leases of every name against the
// computer's one cap, and while the names disagree that cap is the smallest
// number any of them saved: the bigger one never runs past it.
func TestAPullUnderAnyAliasIsBoundByTheMachinesOneCap(t *testing.T) {
	c := oneCapSetup(t)
	first := c.attach(t, 1)
	c.queue(t)
	if got := c.pull(c.h, first.Credential); got != http.StatusOK {
		t.Fatalf("the first name's pull: HTTP %d; want a job", got)
	}
	*c.login = "santosh"
	later := c.attach(t, 1)
	c.h.Close()
	savedSlots(t, c.st.Root(), "santosh", 4)

	reopened := New(c.seam, c.cfg)
	defer reopened.Close()
	c.queue(t)
	if got := c.pull(reopened, later.Credential); got != http.StatusNoContent {
		t.Fatalf("a name saved with 4 slots pulled with HTTP %d while the computer's other name holds its 1; want 204", got)
	}
}

// A slot change reaches every name the computer goes by, not only the names
// the person changing it has now: here the person's GitHub login changed
// after the computer registered under the old one. A raise to two lets a slot
// of the old login take a second job, and another of its slots no third.
func TestASlotChangeReachesEveryAliasOfTheMachine(t *testing.T) {
	c := oneCapSetup(t)
	first := c.attach(t, 1)
	*c.login = "santosh"
	later, another := c.attach(t, 1), c.attach(t, 1)
	*c.login = "santosh-renamed"
	if w := c.call(c.h, "PUT", "/v1/runners/"+url.PathEscape(oneCapMachine), "", `{"slots":2}`); w.Code != http.StatusOK {
		t.Fatalf("slots through the roster's id: HTTP %d %s", w.Code, w.Body)
	}
	c.queue(t)
	if got := c.pull(c.h, first.Credential); got != http.StatusOK {
		t.Fatalf("the first name's pull: HTTP %d; want a job", got)
	}
	c.queue(t)
	if got := c.pull(c.h, later.Credential); got != http.StatusOK {
		t.Fatalf("the old login's pull after a raise to 2: HTTP %d; want the second job", got)
	}
	c.queue(t)
	if got := c.pull(c.h, another.Credential); got != http.StatusNoContent {
		t.Fatalf("another slot of the old login pulled with both slots in use: HTTP %d; want 204", got)
	}
}

// savedSlots rewrites the saved slots of handle's rows in the registry to n.
func savedSlots(t *testing.T, root, handle string, n int) {
	t.Helper()
	path := filepath.Join(root, "runners.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows map[string]map[string]any
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	changed := 0
	for _, row := range rows {
		w, ok := row["Worker"].(map[string]any)
		if !ok || w["Handle"] != handle {
			continue
		}
		row["Slots"], w["Slots"] = n, n
		changed++
	}
	if changed == 0 {
		t.Fatalf("no saved row for %s", handle)
	}
	data, _ = json.Marshal(rows)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

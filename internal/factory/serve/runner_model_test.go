package serve

import (
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A RUNNER'S ROW NAMES THE ONE MODEL ITS STEPS RUN ON when its worker said one
// at its newest attach (its person's Task models policy pins one model), and
// none when the worker routes each role itself: never a guess. A model that is
// not one line of at most 200 bytes is refused at attach.
func TestARunnerRowNamesTheOneModelItsWorkerSaid(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	attach := api.RunnerAttach{Runner: "build-02", Name: "build-02", Owner: "owner", Kind: api.RunnerCI, Slots: 2, TakesUnassigned: map[string]bool{"*": true}}
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 201, nil)
	var list api.Runners
	f.request(t, "GET", "/v1/runners", "operator-secret", nil, 200, &list)
	if len(list.Runners) != 1 || list.Runners[0].Model != "" {
		t.Fatalf("a routing worker = %+v", list.Runners)
	}
	f.now = f.now.Add(1)
	attach.Model = "deepseek/deepseek-v4.1-flash"
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 201, nil)
	f.request(t, "GET", "/v1/runners", "operator-secret", nil, 200, &list)
	if len(list.Runners) != 1 || list.Runners[0].Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("runner = %+v", list.Runners)
	}
	attach.Model = strings.Repeat("m", 201)
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 422, nil)
	attach.Model = "one\ntwo"
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 422, nil)
}

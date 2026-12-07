package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// A RUNNER'S ROW SAYS WHAT MACHINE IT IS: the operating system and core count
// its worker said at its newest attach. A worker that said neither shows
// neither, never a guess.
func TestARunnerRowCarriesItsMachinesOSAndCores(t *testing.T) {
	f := peopleV2Setup(t, api.FactoryTeam)
	attach := api.RunnerAttach{Runner: "build-02", Name: "build-02", Owner: "owner", Kind: api.RunnerCI, Slots: 2, TakesUnassigned: map[string]bool{"*": true}}
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 201, nil)
	var list api.Runners
	f.request(t, "GET", "/v1/runners", "operator-secret", nil, 200, &list)
	if len(list.Runners) != 1 || list.Runners[0].OS != "" || list.Runners[0].Cores != 0 {
		t.Fatalf("a silent worker = %+v", list.Runners)
	}
	f.now = f.now.Add(1)
	attach.OS, attach.Cores = "linux", 16
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 201, nil)
	f.request(t, "GET", "/v1/runners", "operator-secret", nil, 200, &list)
	if len(list.Runners) != 1 || list.Runners[0].OS != "linux" || list.Runners[0].Cores != 16 {
		t.Fatalf("runner = %+v", list.Runners)
	}
	attach.Cores = api.MaxRunnerCores + 1
	f.request(t, "POST", "/v1/runners/attach", "operator-secret", attach, 422, nil)
}

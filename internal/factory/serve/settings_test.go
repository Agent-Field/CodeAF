package serve

import (
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"testing"
)

func TestFactoryRunnerPolicyRoutesValidateAndRequireOperator(t *testing.T) {
	f := peopleV2Setup(t, "team")
	f.request(t, "GET", "/v1/settings", "operator-secret", nil, 200, nil)
	seconds := 90
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{RunnerTimeoutSeconds: &seconds}, 200, nil)
	saved, err := f.st.RunnerSettings()
	if err != nil || saved.RunnerTimeoutSeconds != 90 {
		t.Fatal(saved, err)
	}
	zero := 0
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{RunnerTimeoutSeconds: &zero}, 422, nil)
	saved, _ = f.st.RunnerSettings()
	if saved.RunnerTimeoutSeconds != 90 || saved.KeepOutputDays != store.DefaultKeepOutputDays {
		t.Fatal("invalid write changed policy", saved)
	}
	f.request(t, "PATCH", "/v1/settings", "", api.PatchFactorySettings{RunnerTimeoutSeconds: &seconds}, 401, nil)
}

// Read new issues as they arrive is off until the operator turns it on: the
// settings answer it off on a factory that never saved it, a patch turns it
// on, and the other policy stays as it was.
func TestReadOnArrivalIsOffUntilTheOperatorTurnsItOn(t *testing.T) {
	f := peopleV2Setup(t, "team")
	var got api.FactorySettings
	f.request(t, "GET", "/v1/settings", "operator-secret", nil, 200, &got)
	if got.ReadOnArrival {
		t.Fatal("read on arrival is on in a new factory")
	}
	on := true
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{ReadOnArrival: &on}, 200, &got)
	saved, err := f.st.RunnerSettings()
	if err != nil || !saved.ReadOnArrival || !got.ReadOnArrival || saved.RunnerTimeoutSeconds != store.DefaultRunnerTimeoutSeconds {
		t.Fatal(saved, got, err)
	}
}

// THE OPERATOR PRICES A RUNNER MACHINE BY THE HOUR in the factory's settings:
// a price is set per machine, zero takes it off, a price outside the bound is
// refused whole, and nobody signed out may write one.
func TestTheOperatorPricesARunnerMachineByTheHour(t *testing.T) {
	f := peopleV2Setup(t, "team")
	var got api.FactorySettingsView
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{RunnerPrices: map[string]float64{"build-02": 1.5, "build-03": 3}}, 200, &got)
	if got.RunnerPrices["build-02"] != 1.5 || got.RunnerPrices["build-03"] != 3 {
		t.Fatalf("prices = %+v", got.RunnerPrices)
	}
	// A reply names only the machines that still have a price, so it is decoded fresh.
	got = api.FactorySettingsView{}
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{RunnerPrices: map[string]float64{"build-03": 0}}, 200, &got)
	if _, kept := got.RunnerPrices["build-03"]; kept || got.RunnerPrices["build-02"] != 1.5 {
		t.Fatalf("after taking one off = %+v", got.RunnerPrices)
	}
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{RunnerPrices: map[string]float64{"build-02": -1}}, 422, nil)
	f.request(t, "PATCH", "/v1/settings", "operator-secret", api.PatchFactorySettings{RunnerPrices: map[string]float64{"build-02": factory.MaxRunnerUSDPerHour + 1}}, 422, nil)
	f.request(t, "PATCH", "/v1/settings", "", api.PatchFactorySettings{RunnerPrices: map[string]float64{"build-02": 9}}, 401, nil)
	saved, err := f.st.RunnerSettings()
	if err != nil || saved.RunnerPrices["build-02"] != 1.5 || len(saved.RunnerPrices) != 1 {
		t.Fatal(saved, err)
	}
}

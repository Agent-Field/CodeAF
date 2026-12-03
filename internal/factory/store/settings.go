package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const (
	DefaultRunnerTimeoutSeconds = factory.DefaultRunnerTimeoutSeconds
	DefaultKeepOutputDays       = factory.DefaultKeepOutputDays
	DefaultKeepOutputMB         = factory.DefaultKeepOutputMB
)

// RunnerSettings is non-secret policy shared by the host and its local workers.
type RunnerSettings struct {
	RunnerTimeoutSeconds int `json:"runner_timeout_s"`
	KeepOutputDays       int `json:"keep_output_days"`
	KeepOutputMB         int `json:"keep_output_mb"`
	// ReadOnArrival is "Read new issues as they arrive": the arrival read of
	// each new issue and the look closer before an automatic start. Off until
	// the operator turns it on: off, the factory's AI reads nothing by itself
	// and runs only when a person clicks Read or Look closer.
	ReadOnArrival bool `json:"read_on_arrival"`
	// ExternalLinkPreviews allows a member to request an external preview with site consent.
	ExternalLinkPreviews    bool `json:"external_link_previews,omitempty"`
	ExternalLinkPreviewsRev int  `json:"external_link_previews_rev"`
	// AgentRunner is where an organization workstream's agent runs, the
	// operator's choice (factory.AgentRunnerDriver or factory.AgentRunnerServer).
	// EMPTY IS NO CHOICE MADE, and stays empty when another setting is saved:
	// the server reads it as "server" once it can run agents and "driver"
	// before (serve's runnerOf), because a driver's laptop agent has none of a
	// workstream's tools (final run E2 #3, E3 F3).
	AgentRunner string `json:"agent_runner,omitempty"`
	// RunnerPrices is the operator's price per hour, in US dollars, of each
	// runner machine by the name it registered under. A machine not listed
	// is unpriced: its runner time carries no amount
	// ([factory.RunnerTime]).
	RunnerPrices map[string]float64 `json:"runner_prices,omitempty"`
}

// MaxRunnerPrices is how many machines the operator may price.
const MaxRunnerPrices = 256

// runnerPricesValid says every price names a machine of one line, at most
// 255 bytes, and is a valid price per hour.
func runnerPricesValid(prices map[string]float64) bool {
	if len(prices) > MaxRunnerPrices {
		return false
	}
	for machine, usd := range prices {
		if machine == "" || machine != strings.TrimSpace(machine) || len(machine) > 255 || strings.ContainsAny(machine, "\r\n") || !factory.ValidRunnerUSDPerHour(usd) {
			return false
		}
	}
	return true
}

func DefaultRunnerSettings() RunnerSettings {
	return RunnerSettings{RunnerTimeoutSeconds: DefaultRunnerTimeoutSeconds, KeepOutputDays: DefaultKeepOutputDays, KeepOutputMB: DefaultKeepOutputMB}
}
func (v RunnerSettings) Valid() bool {
	return factory.KnownAgentRunner(v.AgentRunner) && v.RunnerTimeoutSeconds >= factory.MinRunnerTimeoutSeconds && v.RunnerTimeoutSeconds <= factory.MaxRunnerTimeoutSeconds && v.KeepOutputDays >= factory.MinKeepOutputDays && v.KeepOutputDays <= factory.MaxKeepOutputDays && v.KeepOutputMB >= factory.MinKeepOutputMB && v.KeepOutputMB <= factory.MaxKeepOutputMB && runnerPricesValid(v.RunnerPrices)
}
func (st *Store) RunnerSettings() (RunnerSettings, error) {
	out := DefaultRunnerSettings()
	raw, err := os.ReadFile(filepath.Join(st.root, "runner-settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &out) != nil || !out.Valid() {
		return DefaultRunnerSettings(), errors.New("invalid runner settings")
	}
	return out, nil
}

// ChangeRunnerSettings validates and replaces one snapshot under a cross-process lock.
func (st *Store) ChangeRunnerSettings(change func(*RunnerSettings) error) (RunnerSettings, error) {
	var out RunnerSettings
	err := st.underLock(filepath.Join(st.root, "runner-settings.lock"), func() error {
		var err error
		out, err = st.RunnerSettings()
		if err != nil {
			return err
		}
		if err = change(&out); err != nil {
			return err
		}
		if !runnerPricesValid(out.RunnerPrices) {
			return fmt.Errorf("a runner price names a machine and is more than $0 and at most $%d an hour, for at most %d machines", factory.MaxRunnerUSDPerHour, MaxRunnerPrices)
		}
		if !out.Valid() {
			return fmt.Errorf("runner timeout must be %d–%d seconds, output age %d–%d days and output size %d–%d MB", factory.MinRunnerTimeoutSeconds, factory.MaxRunnerTimeoutSeconds, factory.MinKeepOutputDays, factory.MaxKeepOutputDays, factory.MinKeepOutputMB, factory.MaxKeepOutputMB)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		return writeAtomic(filepath.Join(st.root, "runner-settings.json"), append(raw, '\n'))
	})
	return out, err
}

// Log retention leaves execution results and proof intact. Unknown log times stay unknown.
// Only an explicitly saved policy changes old stores; the next item write collects the trimmed bytes.
func (st *Store) retainOutput(it *factory.Item) {
	if it.Stream == nil {
		return
	}
	st.outputKeep().apply(it, st.now())
}

// SetOutputPolicy binds a local runner before it starts; subsequent reads follow live app settings.
func (st *Store) SetOutputPolicy(policy func() (days, bytes int)) { st.outputPolicy = policy }

package appwire

import (
	"context"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureFactorySetupReadiness = "factory.setup_readiness"
const FeatureFactoryRunnerJoinCommand = "factory.runner_join_command"

type FactorySetupReadiness = api.FactorySetupReadiness

type FactoryReadinessReader interface {
	FactorySetupReadiness(context.Context, string) (FactorySetupReadiness, error)
}

// FactoryRunnerJoinCommand is the CLI argument template for this connection.
// Replace the argument at SessionArg with the person's Factory session. The
// held credential never crosses appwire. A GitHub join link can be passed to
// codeaf runner join instead, which redeems it interactively.
type FactoryRunnerJoinCommand struct {
	Argv       []string `json:"argv"`
	SessionArg int      `json:"session_arg"`
	JoinLink   bool     `json:"join_link"`
}

type FactoryRunnerJoiner interface {
	FactoryRunnerJoinCommand(context.Context, string) (FactoryRunnerJoinCommand, error)
}

func init() {
	methods[FeatureFactorySetupReadiness] = typed(func(e Engine, p FactoryRef) (*FactorySetupReadiness, error) {
		f, ok := e.(FactoryReadinessReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not offer setup readiness")
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := f.FactorySetupReadiness(ctx, id)
		return &out, err
	})
	methods[FeatureFactoryRunnerJoinCommand] = typed(func(e Engine, p FactoryRef) (*FactoryRunnerJoinCommand, error) {
		f, ok := e.(FactoryRunnerJoiner)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not offer a runner join command")
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := f.FactoryRunnerJoinCommand(ctx, id)
		return &out, err
	})
}

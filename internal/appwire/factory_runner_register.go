package appwire

import (
	"context"
	"strings"
)

const FeatureFactoryRunnerRegister = "factory.runner_register"

// FactoryRunnerRegistration acknowledges the local start. Read factory.runners
// to confirm that the connected Factory has accepted the runner.
type FactoryRunnerRegistration struct {
	State string `json:"state" enum:"starting"`
}

type FactoryRunnerRegistrar interface {
	FactoryRunnerRegister(context.Context, string) (FactoryRunnerRegistration, error)
}

func init() {
	methods[FeatureFactoryRunnerRegister] = typed(func(e Engine, p FactoryRef) (*FactoryRunnerRegistration, error) {
		f, ok := e.(FactoryRunnerRegistrar)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not register runners")
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := f.FactoryRunnerRegister(ctx, id)
		return &out, err
	})
}

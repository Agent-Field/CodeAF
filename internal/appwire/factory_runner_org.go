package appwire

import (
	"context"
	"encoding/json"
	"strings"
)

// ── MAKING ONE OF THE OPERATOR'S RUNNERS THE ORGANIZATION'S ────────────────
//
// factory.runner_org {factory, runner, org} says whether one computer the
// caller owns is the organization's ("Build runners owned by Acme") or their
// own. It is carried to the factory's PUT /v1/org/runners/{runner}, which only
// the operator of a team factory may send. It changes the roster's owner
// words and nothing else: the runner takes the same jobs, runs as the same
// sign-in, and is listed to the same people. factory.runners reads the
// result as runners[].org_owned and org_name.
//
// A WRITE IS SENT ONCE, as factory.runner_slots is. An outcome the engine
// cannot confirm is [CodeUncertain].

// FeatureFactoryRunnerOrg is announced in hello when the engine serves
// factory.runner_org. Whether the connected factory takes it is its own
// feature, org_runners.
const FeatureFactoryRunnerOrg = "factory.runner_org"

// FactoryRunnerOrgParams is the whole request. Org is a pointer so that an
// absent value is refused rather than read as false.
type FactoryRunnerOrgParams struct {
	Factory string `json:"factory"`
	Runner  string `json:"runner"`
	Org     *bool  `json:"org"`
}

// FactoryRunnerOrgDone repeats what the factory confirmed.
type FactoryRunnerOrgDone struct {
	Factory string `json:"factory"`
	Runner  string `json:"runner"`
	Org     bool   `json:"org"`
}

// FactoryRunnerOrgSetter is the engine's half of factory.runner_org.
type FactoryRunnerOrgSetter interface {
	FactoryRunnerOrg(ctx context.Context, p FactoryRunnerOrgParams) (FactoryRunnerOrgDone, error)
}

func withFactoryRunnerOrgFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryRunnerOrgSetter); ok {
		hello = withFeature(hello, FeatureFactoryRunnerOrg)
	}
	return hello
}

func init() {
	const name = FeatureFactoryRunnerOrg
	methods[name] = shaped[FactoryRunnerOrgParams, FactoryRunnerOrgDone](func(e Engine, raw json.RawMessage) (*FactoryRunnerOrgDone, error) {
		a, ok := e.(FactoryRunnerOrgSetter)
		if _, isFactory := e.(Factory); !ok || !isFactory {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		var p FactoryRunnerOrgParams
		if err := decodeStrict(name, raw, &p); err != nil {
			return nil, err
		}
		var err error
		if p.Factory, err = factoryID(strings.TrimSpace(p.Factory)); err != nil {
			return nil, err
		}
		if !CheckRunnerID(p.Runner) {
			return nil, Errorf(CodeBadParams, "runner must be a computer id as listed")
		}
		if p.Org == nil {
			return nil, Errorf(CodeBadParams, "org is true or false")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := a.FactoryRunnerOrg(ctx, p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

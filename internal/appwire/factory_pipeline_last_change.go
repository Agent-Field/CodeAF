package appwire

import (
	"context"
	"encoding/json"
	"time"
)

// ── WHO LAST CHANGED A REPOSITORY'S PIPELINE FILE ───────────────────────────
//
// factory.pipeline_last_change answers the newest default-branch commit of a
// repository's .codeaf/factory.yaml: its SHA, the author's GitHub login (by)
// when GitHub links one, the commit's author name (by_name) and its time (at).
// State "missing" says the default branch never held the file, and then
// nothing else is said. It asks the factory's caller-scoped route
// GET /v1/repos/{owner}/{repo}/pipeline/last-change ONCE, as the person who
// holds the connection now; the engine supplies no GitHub token of its own,
// and nothing is written. Failures are edit-source's: github_expired,
// not_found, forbidden or engine.
//
// An engine that is not a [FactoryPipelineLastChangeReader] answers
// unknown_method and does not announce [FeatureFactoryPipelineLastChange].

// FeatureFactoryPipelineLastChange is announced in hello when the engine
// serves factory.pipeline_last_change.
const FeatureFactoryPipelineLastChange = "factory.pipeline_last_change"

// factoryPipelineLastChangeBudget covers the route's own sixty seconds.
const factoryPipelineLastChangeBudget = 75 * time.Second

// FactoryPipelineLastChangeParams names the repository.
type FactoryPipelineLastChangeParams struct {
	Factory string `json:"factory"`
	Repo    string `json:"repo"`
}

// FactoryPipelineLastChange is the answer.
type FactoryPipelineLastChange struct {
	Factory string     `json:"factory"`
	Repo    string     `json:"repo"`
	Path    string     `json:"path"`
	State   string     `json:"state" enum:"file,missing"`
	SHA     string     `json:"sha,omitempty"`
	By      string     `json:"by,omitempty"`
	ByName  string     `json:"by_name,omitempty"`
	At      *time.Time `json:"at,omitempty"`
}

// FactoryPipelineLastChangeReader is the engine's half of
// factory.pipeline_last_change.
type FactoryPipelineLastChangeReader interface {
	FactoryPipelineLastChange(ctx context.Context, p FactoryPipelineLastChangeParams) (FactoryPipelineLastChange, error)
}

func init() {
	methods["factory.pipeline_last_change"] = shaped[FactoryPipelineLastChangeParams, FactoryPipelineLastChange](readPipelineLastChange)
}

func readPipelineLastChange(e Engine, raw json.RawMessage) (*FactoryPipelineLastChange, error) {
	const name = "factory.pipeline_last_change"
	l, ok := e.(FactoryPipelineLastChangeReader)
	if _, isFactory := e.(Factory); !ok || !isFactory {
		return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
	}
	if !json.Valid(raw) {
		return nil, Errorf(CodeBadParams, "%s: the params are not one JSON value", name)
	}
	var p FactoryPipelineLastChangeParams
	if err := decodeStrict(name, raw, &p); err != nil {
		return nil, err
	}
	var err error
	if p.Factory, p.Repo, err = checkPipelineRepo(p.Factory, p.Repo); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), factoryPipelineLastChangeBudget)
	defer cancel()
	out, err := l.FactoryPipelineLastChange(ctx, p)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

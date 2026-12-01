package appwire

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureFactorySetupReadiness = "factory.setup_readiness"
const FeatureFactoryRunnerJoinCommand = "factory.runner_join_command"

// FactorySetupReadiness combines the authenticated repository and runner
// reads. AvailableRepos is from the source's last successful repository read;
// an absent read time means reachability is unknown.
type FactorySetupReadiness struct {
	WatchedRepos        []string   `json:"watched_repos"`
	AvailableRepos      *[]string  `json:"available_repos,omitempty"`
	AvailableReadAt     *time.Time `json:"available_read_at,omitempty"`
	OnlineRunners       *int       `json:"online_runners,omitempty"`
	RunnersNeedProvider *int       `json:"runners_need_provider,omitempty"`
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
		f, err := factoryOf(e, FeatureFactorySetupReadiness)
		if err != nil {
			return nil, err
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		ctx, cancel := factoryCall()
		defer cancel()
		repos, err := f.FactoryRepos(ctx, id)
		if err != nil {
			return nil, err
		}
		out := FactorySetupReadiness{WatchedRepos: nonNil(repos.Watched)}
		if !repos.AvailableReadAt.IsZero() {
			out.AvailableReadAt = &repos.AvailableReadAt
			available := make([]string, 0, len(repos.Available))
			for _, repo := range repos.Available {
				available = append(available, repo.Full)
			}
			out.AvailableRepos = &available
		}
		runners, err := f.FactoryRunners(ctx, id)
		if err != nil {
			var wire *Error
			if errors.As(err, &wire) && wire.Code == CodeNotFound {
				return &out, nil
			}
			return nil, err
		}
		online, needProvider := 0, 0
		for _, runner := range runners.Runners {
			switch runner.State {
			case api.RunnerIdle, api.RunnerBusy:
				online++
			case api.RunnerNeedsProvider:
				needProvider++
			}
		}
		out.OnlineRunners, out.RunnersNeedProvider = &online, &needProvider
		return &out, nil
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

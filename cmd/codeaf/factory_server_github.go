package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/guard"
	"github.com/Agent-Field/codeaf/internal/home"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// factoryServerGitHubBase is the GitHub API for the server's own reads, "" for
// GitHub's own; a test points it at a stand-in.
var factoryServerGitHubBase = ""

// factoryServerSeam keeps app grants on read doors; workers retain their own credentials.
func factoryServerSeam(st *store.Store, tokensPath string, limit *githubLimit) factory.Seam {
	grantPath := factorygithub.GrantPath(tokensPath)
	readToken := func(ctx context.Context) string {
		token, _, _ := factorygithub.ReadTokenAt(ctx, home.Dir(), grantPath)
		return token
	}
	registerFactoryTierResolver(st, home.Dir(), grantPath)
	seam := factory.LocalSeam(st, time.Now(), factoryRunnerDoors(st), factoryServerPipelineOption(st), factory.WithRepoDirs(st.CheckoutDir),
		factory.WithRepoLister(func(ctx context.Context) ([]factory.RepoInfo, error) {
			grant, via, err := factorygithub.ReadCredentialAt(ctx, home.Dir(), grantPath, http.Client{}, time.Now)
			token := grant.Token
			if err != nil || token == "" {
				return nil, err
			}
			if via == factorygithub.ViaSharedApp {
				repos, err := forge.NewClient(token).SharedRepos(ctx, grant.Identity())
				return factorygithub.RepoInfos(repos), err
			}
			repos, err := forge.NewClient(token).Repos(ctx)
			return factorygithub.RepoInfos(repos), err
		}), factory.WithRefetch(factoryMemberRefetch(factorygithub.Refetcher(st, func(ctx context.Context) *factorygithub.Source {
			return factoryGitHubSource(ctx, st, factoryMemberToken(readToken), true)
		}))))
	seam.GitHub = func(ctx context.Context) (factory.GitHubLink, error) {
		token, via, err := factorygithub.ReadTokenAt(ctx, home.Dir(), grantPath)
		if err != nil || token == "" {
			return factory.GitHubLink{}, err
		}
		// An App installation is said as the account it is installed on.
		if app := factorygithub.ServerApp(); via == factorygithub.ViaApp && app != nil {
			info, err := app.Installation(ctx)
			return factory.GitHubLink{Login: info.Account, Via: via}, err
		}
		login, err := forge.NewClient(token).Me(ctx)
		limit.saw(err)
		return factory.GitHubLink{Login: login, Via: via}, err
	}
	return nudgeOnWatch(seam, st)
}

// startFactoryServerPoll rebuilds the read source per tick so replacing a grant takes effect.
//
// AFTER RUNS ON EVERY TICK, with or without a GitHub source: it is the
// go-ahead pass ([intake.Intake.GoAheads]), which reads nothing from GitHub,
// and a team server is the factory whose go-aheads must hold with every app
// closed. Its error is never the poll's: a launch the factory refused is
// written on the job and tried again next tick, and counting it as a failed
// read would back GitHub reads off for up to ten minutes.
// The returned stop cancels and joins the current pass before its owner releases the store.
func startFactoryServerPoll(ctx context.Context, st *store.Store, tokensPath string, limit *githubLimit, checks factorygithub.MemberChecks, after func(context.Context) error) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	guard.Go("factory/server-read", func() {
		defer close(done)
		waker := factorygithub.NewWaker(st)
		cursor := ""
		failed := 0
		for ctx.Err() == nil {
			if src := factoryServerPollSource(ctx, st, tokensPath, checks); src != nil {
				next, err := factorygithub.PollOnce(ctx, src, st, cursor, time.Now)
				cursor = next
				limit.saw(err)
				if err != nil {
					failed++
				} else {
					failed = 0
				}
			}
			if after != nil && ctx.Err() == nil {
				_ = after(ctx)
			}
			if !waker.Wait(ctx, factorygithub.Backoff(factoryPollEvery, failed)) {
				return
			}
		}
	})
	return func() { cancel(); <-done }
}

// factoryServerPollSource is one tick's read source for the organization's
// server: rebuilt every tick so replacing a grant takes effect, and reading
// check runs as each job's person when the server's own connection is refused
// them (checks; nil lends nobody's access).
func factoryServerPollSource(ctx context.Context, st *store.Store, tokensPath string, checks factorygithub.MemberChecks) *factorygithub.Source {
	token := func(ctx context.Context) string {
		t, _, _ := factorygithub.ReadTokenAt(ctx, home.Dir(), factorygithub.GrantPath(tokensPath))
		return t
	}
	src := factoryGitHubSource(ctx, st, token, true)
	if src != nil && checks != nil {
		src.SetMemberChecks(checks)
	}
	return src
}

// registerFactoryTierResolver runs before page reads, even without a usable poll.
// Resolve the read grant per attempt so replacing it takes effect on retry.
func registerFactoryTierResolver(st *store.Store, profileDir, grantPath string) {
	if st == nil {
		return
	}
	st.SetTierResolver(func(ctx context.Context, it factory.Item) (factory.Tier, time.Time, error) {
		token, _, err := factorygithub.ReadTokenAt(ctx, profileDir, grantPath)
		if err != nil || token == "" {
			return "", time.Time{}, errors.New("factory read credential is unavailable")
		}
		return factorygithub.New(forge.NewClient(token), nil, nil).ResolveTier(ctx, it)
	})
}

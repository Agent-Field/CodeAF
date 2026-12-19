package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/factory"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/pipeline"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/home"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// ── A MEMBER'S GITHUB READS ON THE ORGANIZATION'S SERVER ──────────────────
//
// On an organization's server every GitHub read made for a member's request
// (a create's read of the repository's pipeline, a start's recheck of its
// issue, the code owners on a job) uses that member's own GitHub access, the
// access the job doors use (internal/factory/serve's memberGitHub). The
// server marks such a request ([factorygithub.WithMember]); a read for it
// never falls back to a connection the server holds. A member with no access
// reads nothing and is told what to add ([factory.NeedsGitHubAccess]).
//
// Each member's access keeps its own loaders, so one member's read is never
// answered from another's: the cache is keyed by both the member and the access.

// factoryMemberGitHubBase is the GitHub API members' reads call, "" for
// GitHub's own; a test points it at a stand-in.
var factoryMemberGitHubBase = ""

// factoryServerChecks opens the check runs of a job's pull request with the
// GitHub access of the member who is that job's person, for the server's own
// follow loop ([startFactoryServerPoll]): the server reads GitHub with a
// fine-grained token that can never read check runs, so when its read is
// refused, [factorygithub.Source] asks again as that member. lookup is the
// server's answer for a handle (serve.Handler.CheckReadAccess). A lookup
// error is returned as is (the Source swallows it); a member with no access,
// or a blank token, is nil, nil, which lends nothing. The member's token is
// only ever lent for that one read of check runs: it is never stored, cached
// or logged, and the reader it opens has no reach beyond check runs.
func factoryServerChecks(lookup func(handle string) (string, error)) factorygithub.MemberChecks {
	if lookup == nil {
		return nil
	}
	return func(_ context.Context, handle string) (factorygithub.CheckReader, error) {
		token, err := lookup(handle)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(token) == "" {
			return nil, nil
		}
		if factoryMemberGitHubBase != "" {
			return forge.NewClientAt(token, factoryMemberGitHubBase), nil
		}
		return forge.NewClient(token), nil
	}
}

func factoryMemberClient(read func() (string, error)) interface {
	factorygithub.PipelineAPI
	factorygithub.PeopleAPI
} {
	token, err := read()
	if err != nil || token == "" {
		return nil
	}
	if factoryMemberGitHubBase != "" {
		return forge.NewClientAt(token, factoryMemberGitHubBase)
	}
	return forge.NewClient(token)
}

var factoryMemberCaches = struct {
	sync.Mutex
	rules  map[string]*factorygithub.PipelineLoader
	people map[string]*factorygithub.PeopleLoader
	// last is each repository's last pipeline read a member's request made,
	// what the server shows when no member's request is in hand.
	last map[string]pipeline.File
}{rules: map[string]*factorygithub.PipelineLoader{}, people: map[string]*factorygithub.PeopleLoader{}, last: map[string]pipeline.File{}}

func memberCacheKey(handle, token string) string {
	sum := sha256.Sum256([]byte(token))
	return handle + ":" + hex.EncodeToString(sum[:])
}

func factoryMemberRules(ctx context.Context, token string) *factorygithub.PipelineLoader {
	handle, read := factorygithub.MemberSource(ctx)
	key := memberCacheKey(handle, token)
	factoryMemberCaches.Lock()
	defer factoryMemberCaches.Unlock()
	if loader := factoryMemberCaches.rules[key]; loader != nil {
		return loader
	}
	loader := factorygithub.NewMemberPipelineLoader(func(context.Context) factorygithub.PipelineAPI { return factoryMemberClient(read) })
	factoryMemberCaches.rules[key] = loader
	return loader
}

func factoryMemberPeople(ctx context.Context, token string) *factorygithub.PeopleLoader {
	handle, read := factorygithub.MemberSource(ctx)
	key := memberCacheKey(handle, token)
	factoryMemberCaches.Lock()
	defer factoryMemberCaches.Unlock()
	if loader := factoryMemberCaches.people[key]; loader != nil {
		return loader
	}
	loader := factorygithub.NewPeopleLoader(func(context.Context) factorygithub.PeopleAPI { return factoryMemberClient(read) }, nil)
	factoryMemberCaches.people[key] = loader
	return loader
}

// resetFactoryMemberReads closes every member's loaders and forgets the last
// reads, for a test.
func resetFactoryMemberReads() {
	rules, people := detachFactoryMemberReads()
	for _, loader := range rules {
		loader.Close()
	}
	for _, loader := range people {
		loader.Close()
	}
}

func detachFactoryMemberReads() (map[string]*factorygithub.PipelineLoader, map[string]*factorygithub.PeopleLoader) {
	factoryMemberCaches.Lock()
	defer factoryMemberCaches.Unlock()
	rules, people := factoryMemberCaches.rules, factoryMemberCaches.people
	factoryMemberCaches.rules = map[string]*factorygithub.PipelineLoader{}
	factoryMemberCaches.people = map[string]*factorygithub.PeopleLoader{}
	factoryMemberCaches.last = map[string]pipeline.File{}
	return rules, people
}

// keepMemberRead and lastMemberRead are each repository's last pipeline read
// a member's request made.
func keepMemberRead(repo string, f pipeline.File) {
	factoryMemberCaches.Lock()
	defer factoryMemberCaches.Unlock()
	factoryMemberCaches.last[strings.ToLower(repo)] = f
}

func lastMemberRead(repo string) (pipeline.File, bool) {
	factoryMemberCaches.Lock()
	defer factoryMemberCaches.Unlock()
	f, ok := factoryMemberCaches.last[strings.ToLower(repo)]
	return f, ok
}

// factoryMemberAccess is the member's access for a read marked as theirs:
// member false for a read nobody marked (the server's own work: its intake of
// the repositories the operator watches, through the operator's grant).
func factoryMemberAccess(ctx context.Context, repo string) (token string, member bool, err error) {
	token, member, err = factorygithub.Member(ctx)
	if member && err == nil && strings.TrimSpace(token) == "" {
		err = factory.NeedsGitHubAccess{Repo: repo}
	}
	return token, member, err
}

// factoryMainRead is main's pipeline file for repo, read as ctx says: as the
// member it was marked for, else through this profile's own connection.
func factoryMainRead(ctx context.Context, repo, dir, personal string) (pipeline.File, error) {
	token, member, err := factoryMemberAccess(ctx, repo)
	if !member {
		return factoryRules().Load(ctx, repo, dir, personal)
	}
	if err != nil {
		f := pipeline.Defaults()
		f.Source, f.From = pipeline.SourceDefaults, factory.FromDefault
		return f, err
	}
	f, err := factoryMemberRules(ctx, token).Load(ctx, repo, dir, "")
	if err == nil && f.Source != "" {
		keepMemberRead(repo, f)
	}
	return pipeline.MergePersonal(f, personal, err)
}

// factoryServerRepoRead is a repository's pipeline as the organization's
// server shows it with no member's request in hand (the queue, a list of
// repositories): the last read a member's request made, else the checkout's
// file, else the built-in steps. IT ASKS GITHUB NOTHING: the server reads for
// members only as them, and every reader that decides (a create, a start, a
// merge) reads again with the member's request ([factoryPipelineRead]).
func factoryServerRepoRead(st *store.Store, repo, dir string) (pipeline.File, error) {
	f, ok := lastMemberRead(repo)
	var err error
	switch {
	case ok:
	case strings.TrimSpace(dir) != "":
		f, err = pipeline.Load(dir)
	default:
		f = pipeline.Defaults()
		f.Source, f.From = pipeline.SourceDefaults, factory.FromDefault
	}
	personal := home.Join("factory.yaml")
	if st == nil {
		return pipeline.MergePersonal(f, personal, err)
	}
	return pipeline.WithFactoryCopy(f, err, st, repo, personal)
}

// factoryServerPipelineOption is [factoryPipelineOption] for the
// organization's server: the seam's recipes are only shown, so they are read
// with [factoryServerRepoRead] and never through a connection the server
// holds.
func factoryServerPipelineOption(st *store.Store) factory.LocalOption {
	return factory.WithOptions(pipeline.LocalFiles(),
		factory.WithRepositoryRecipeLoader(func(repo, dir string) (factory.Recipe, []factory.Problem, error) {
			f, err := factoryServerRepoRead(st, repo, dir)
			return f.Recipe(), f.RecipeProblems(), err
		}),
		factory.WithJobRecipeLoader(func(it factory.Item, dir string) (factory.Recipe, []factory.Problem, error) {
			f, err := pipeline.JobFile(it, home.Join("factory.yaml"), func(withCopy bool) (pipeline.File, error) {
				if !withCopy {
					return factoryServerRepoRead(nil, factory.RepoOf(it), dir)
				}
				return factoryServerRepoRead(st, factory.RepoOf(it), dir)
			})
			return f.Recipe(), f.RecipeProblems(), err
		}))
}

// factoryMemberToken is token for the server's own work, and for a member's
// request the member's own access ("" for none): never the server's.
func factoryMemberToken(token func(context.Context) string) func(context.Context) string {
	return func(ctx context.Context) string {
		if member, ok, err := factorygithub.Member(ctx); ok {
			if err != nil {
				return ""
			}
			return member
		}
		return token(ctx)
	}
}

var errNoMemberGitHub = errors.New("this member has no GitHub access on the organization's server")

// factoryMemberProfile and factoryMemberOwners are the people reads for a
// member's request, as that member; the server's own work keeps people.
func factoryMemberProfile(people func() *factorygithub.PeopleLoader) func(context.Context, string) (factory.GitHubPerson, error) {
	return func(ctx context.Context, handle string) (factory.GitHubPerson, error) {
		token, member, err := factorygithub.Member(ctx)
		switch {
		case !member:
			return people().Profile(ctx, handle)
		case err != nil:
			return factory.GitHubPerson{}, err
		case token == "":
			return factory.GitHubPerson{}, errNoMemberGitHub
		}
		return factoryMemberPeople(ctx, token).Profile(ctx, handle)
	}
}

func factoryMemberOwners(people func() *factorygithub.PeopleLoader) func(context.Context, string) ([]factory.CodeOwner, error) {
	return func(ctx context.Context, repo string) ([]factory.CodeOwner, error) {
		token, member, err := factoryMemberAccess(ctx, repo)
		switch {
		case !member:
			return people().Owners(ctx, repo)
		case err != nil:
			return nil, err
		}
		return factoryMemberPeople(ctx, token).Owners(ctx, repo)
	}
}

// factoryMemberRefetch is refetch, a job's GitHub item read again, refused in
// words for a member's request when the member has no GitHub access: the read
// itself is made as the member ([factoryMemberToken]).
func factoryMemberRefetch(refetch func(context.Context, factory.Item) error) func(context.Context, factory.Item) error {
	return func(ctx context.Context, it factory.Item) error {
		if _, member, err := factoryMemberAccess(ctx, factory.RepoOf(it)); member && err != nil {
			return err
		}
		return refetch(ctx, it)
	}
}

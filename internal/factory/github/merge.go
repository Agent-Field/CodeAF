package github

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// merger is the write a client needs beyond [API] to merge. A client without
// it cannot merge, and says so rather than pretending.
type merger interface {
	MergePullRequest(ctx context.Context, owner, repo string, number int, sha, method string) (forge.Merged, error)
	MergeMethods(ctx context.Context, owner, repo string) ([]string, error)
}

// mergePull merges the job's pull request at exactly the commit the action
// names. The gate ([factory.MergeGate]) has already passed on fresh facts;
// this is the forge's own last word, and GitHub refuses a head that moved.
func (s *Source) mergePull(ctx context.Context, owner, name string, a factory.Action) (forge.Posted, error) {
	review := a.Item.Merging
	if err := review.CheckReview(a.Item, a.Commit); err != nil {
		return forge.Posted{}, err
	}
	if review.State != factory.MergeMerging || !strings.EqualFold(owner+"/"+name, review.Repo) || a.BeforeWrite == nil {
		return forge.Posted{}, errors.New(factory.MergeReviewRequired)
	}
	m, ok := s.api.(merger)
	if !ok {
		return forge.Posted{}, fmt.Errorf("this github client cannot merge: %w", factory.ErrReadOnly)
	}
	pr := a.Item.PullRequest
	if pr == nil || pr.Number <= 0 {
		return forge.Posted{}, errors.New("a merge needs the job's pull request")
	}
	if strings.TrimSpace(a.Commit) == "" {
		return forge.Posted{}, errors.New("a merge needs the exact commit to merge")
	}
	method := strings.TrimSpace(a.Method)
	if method == "" {
		allowed, err := m.MergeMethods(ctx, owner, name)
		if err != nil {
			return forge.Posted{}, err
		}
		if len(allowed) == 0 {
			return forge.Posted{}, fmt.Errorf("%s/%s allows no merge method", owner, name)
		}
		method = allowed[0]
	}
	// Check after method lookup and again after the final network read.
	// The lease or approval can be withdrawn while GitHub answers.
	if err := a.BeforeWrite(ctx); err != nil {
		return forge.Posted{}, err
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	fresh, err := s.api.Pull(readCtx, owner, name, pr.Number)
	if err != nil {
		return forge.Posted{}, err
	}
	if err := readCtx.Err(); err != nil {
		return forge.Posted{}, err
	}
	if fresh.Number != review.PR || fresh.Base != review.BaseBranch || fresh.HeadSHA != review.Commit || fresh.Draft || pullFollowState(fresh) != factory.PROpen || fresh.Mergeable == nil || !*fresh.Mergeable {
		return forge.Posted{}, errors.New("the pull request changed. Review it again before merging")
	}
	if err := a.BeforeWrite(ctx); err != nil {
		return forge.Posted{}, err
	}
	merged, err := m.MergePullRequest(ctx, owner, name, pr.Number, a.Commit, method)
	if err != nil {
		return forge.Posted{}, err
	}
	return forge.Posted{URL: pr.URL, ID: merged.SHA, Number: pr.Number}, nil
}

// Follow reads the item's pull request again, fresh, for the merge gate.
func (s *Source) Follow(ctx context.Context, it factory.Item) (factory.PullRequest, error) {
	if it.PullRequest == nil || it.PullRequest.Number <= 0 {
		return factory.PullRequest{}, errors.New("this job has opened no pull request")
	}
	owner, name, ok := pullRepo(it)
	if !ok {
		return factory.PullRequest{}, fmt.Errorf("cannot tell which repository %s is on", it.Ref())
	}
	fresh, err := s.followPR(ctx, owner, name, it.PullRequest.Number, it.PullRequest, it.Person())
	if err != nil {
		return factory.PullRequest{}, err
	}
	if fresh.Number <= 0 {
		fresh.Number = it.PullRequest.Number
	}
	if fresh.URL == "" {
		fresh.URL = it.PullRequest.URL
	}
	factory.SettleNoChecks(it.PullRequest, &fresh, s.now())
	return fresh, nil
}

package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/publish"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// PostOptions builds a post executor.
type PostOptions struct {
	// Record binds publishing to consent held by the factory, never model
	// text: with one, every verb needs the job's recorded approval, and a
	// comment or a pull request ends with its `Factory-Approval:` trailer.
	Record *record.Record
	// Source answers the item's source, nil when none.
	Source func(repo string) factory.Source
	// Policy answers the policy lines of the recipe the job runs: the file
	// it was decided on, the factory's copy it carries or main's file
	// ([Options.Recipe]).
	Policy func(it factory.Item) []string
	// Push publishes the item's branch from its folder before a `pr` is
	// opened from it; the wire hands [GitPush]. Nil pushes nothing, and the
	// pull request is opened from whatever the remote already has.
	Push func(dir, branch string, before ...func() error) error
	// Publisher, when set, answers the job's own source and push in place of
	// Source and Push: the organization's server runner writes each job
	// through that job's doors, as the member who started it.
	Publisher func(context.Context, factory.Item) (PublishTarget, error)
}

// NewPostExecutor runs a post stage: one write through the item's source.
func NewPostExecutor(source func(repo string) factory.Source, policy func(repo string) []string) Executor {
	o := PostOptions{Source: source}
	if policy != nil {
		o.Policy = func(it factory.Item) []string { return policy(it.Repo) }
	}
	return NewPostExecutorWith(o)
}

// NewPostExecutorWith runs a post stage: one write through the item's source.
//
// A POST IS NEVER RETRIED. A write that errored may still have landed, and a
// second call could post twice; the error goes back to the runner and a
// person decides. Policy is read first, by code, and a refusal is a result
// with its reason on the proof sheet, not an error.
//
// A PR PUSHES ITS BRANCH FIRST, and never with force: the branch is the one
// the item's worktree was made on (its `branch:` log line), pushed with
// `git push -u origin <branch>` from the round's folder, and only then is the
// pull request opened from it. A push that fails is an error like a write
// that fails, with git's own last line.
func NewPostExecutorWith(o PostOptions) Executor {
	source, policy := o.Source, o.Policy
	return ExecutorFunc(func(ctx context.Context, job Job) (factory.StageResult, error) {
		if err := ctx.Err(); err != nil {
			return factory.StageResult{}, err
		}
		it := job.Item
		verb, rest := splitAsk(job.Stage.Ask)
		action := factory.Action{Verb: verb, Item: it, BeforeWrite: job.BeforeWrite}
		check := func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := factory.CheckPersonStop(it); err != nil {
				return err
			}
			if job.BeforeWrite != nil {
				return job.BeforeWrite(ctx)
			}
			return nil
		}
		switch verb {
		case "comment":
			action.Body = rest
			if action.Body == "" {
				action.Body = defaultBody(it, job.Prior)
			}
		case "label":
			action.Labels = splitList(rest)
		case "pr":
			action.Draft = strings.EqualFold(strings.TrimSpace(rest), "draft")
			action.Branch = branchFor(it)
			action.Body = factory.PublicText(proofList(it, job.Prior) + "\n" + factory.SkippedValidation(it) + factory.AcceptedValidation(it) + "\nby codeaf factory")
		case "close":
		default:
			return factory.StageResult{}, fmt.Errorf("a post stage says comment, label, pr or close")
		}

		var src factory.Source
		pushBranch := o.Push
		if o.Publisher != nil {
			target, err := o.Publisher(ctx, it)
			if err != nil {
				return factory.StageResult{}, err
			}
			src, pushBranch = target.Source, target.Push
		} else if source != nil {
			src = source(it.Repo)
		}
		if src == nil {
			return factory.StageResult{}, fmt.Errorf("%s is not on a source codeaf can post to", it.Ref())
		}
		if policy != nil {
			if ok, why := PolicyAllows(withHouse(policy(it), it), it, action, job.Prior); !ok {
				output := "post refused: " + why
				if shapeOf(why) == shapeTestsFirst {
					output += skippedPolicyWait(it)
				}
				return factory.StageResult{
					Output: output,
					Claims: []factory.Claim{{Text: verb + " refused by policy", OK: false, Evidence: why, Medium: "policy"}},
				}, nil
			}
		}
		// EVERY POST CITES ITS CONSENT. With a record, no verb is written
		// without the job's recorded approval, and a comment or a pull
		// request carries its trailer as the body's last line.
		if o.Record != nil {
			trailer := ""
			var err error
			if factory.PublishedAnyway(it) && ValidTrailer(it.PublishAnyway.Words) && TrailerCommit(it.PublishAnyway.Words) == it.HeadCommit && TrailerHandle(it.PublishAnyway.Words) == it.PublishAnyway.DecidedBy {
				trailer = it.PublishAnyway.Words
			} else {
				trailer, err = o.Record.Trailer(ctx, it.ID)
			}
			if err != nil {
				return factory.StageResult{}, err
			}
			if LocalApproval(trailer) {
				return factory.StageResult{}, ErrLocalApproval
			}
			if verb == "pr" || verb == "comment" {
				action.Body += "\n\n" + trailer
			}
		}
		if verb == "pr" && pushBranch != nil {
			if err := check(); err != nil {
				return factory.StageResult{}, err
			}
			if err := push(pushBranch, job.Dir, it, action.Branch, check); err != nil {
				return factory.StageResult{}, err
			}
		}
		if err := check(); err != nil {
			return factory.StageResult{}, err
		}
		rcpt, err := src.Write(ctx, action)
		if err != nil {
			return factory.StageResult{}, err
		}
		if o.Record != nil {
			cost := 0.0
			if it.Stream != nil {
				cost = it.Stream.Spent
			}
			handle := it.Person()
			if it.Approval != nil && it.Approval.Automatic {
				handle = ""
			}
			if _, err := o.Record.Append(ctx, record.Event{Kind: record.Posted, Job: it.ID, Handle: handle, Cost: cost, Detail: verb + " · " + rcpt.URL}); err != nil {
				return factory.StageResult{}, fmt.Errorf("posted %s · %s; could not record post: %w", verb, rcpt.URL, err)
			}
		}
		if job.Log != nil {
			job.Log("posted " + verb + " · " + rcpt.URL)
		}
		return factory.StageResult{
			Done:   true,
			Output: "posted " + verb + " · " + rcpt.URL,
			Claims: []factory.Claim{{Text: "posted " + verb, OK: true, Evidence: rcpt.URL, Medium: "transcript"}},
		}, nil
	})
}

// splitAsk reads the ask's verb and the words after it; `comment: text` and
// `comment text` both work, and `pull request` is read as pr.
func splitAsk(ask string) (verb, rest string) {
	ask = strings.TrimSpace(ask)
	i := strings.IndexFunc(ask, func(r rune) bool { return unicode.IsSpace(r) || r == ':' })
	if i < 0 {
		return strings.ToLower(ask), ""
	}
	verb, rest = strings.ToLower(ask[:i]), strings.TrimSpace(strings.TrimLeft(ask[i:], ": \t"))
	if verb == "open-pr" {
		verb = "pr"
	}
	return verb, rest
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// defaultBody is the last prior stage's output (2k chars), else the proof.
func defaultBody(it factory.Item, prior []factory.StageResult) string {
	if n := len(prior); n > 0 {
		if out := strings.TrimSpace(prior[n-1].Output); out != "" {
			r := []rune(out)
			if len(r) > 2000 {
				r = r[:2000]
			}
			return string(r)
		}
	}
	return proofList(it, prior)
}

// proofList renders the item's proof claims, and any claims the prior stages
// made, as `✓ … / ✕ …` lines.
func proofList(it factory.Item, prior []factory.StageResult) string {
	claims := append([]factory.Claim(nil), it.Proof...)
	for _, r := range prior {
		claims = append(claims, r.Claims...)
	}
	var lines []string
	for _, c := range claims {
		mark := "✕"
		if c.OK {
			mark = "✓"
		}
		lines = append(lines, mark+" "+c.Text)
	}
	return strings.Join(lines, "\n")
}

// push runs the push and says what went wrong in a sentence.
func push(run func(dir, branch string, before ...func() error) error, dir string, it factory.Item, branch string, before ...func() error) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("codeaf does not know where %s is checked out", strings.TrimSpace(it.Repo))
	}
	err := run(dir, branch, before...)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNoRemote):
		return fmt.Errorf("%s has no remote to push to", it.Ref())
	}
	return &publish.Error{Code: publish.Failure(err, "push"), Detail: err.Error(),
		Err: fmt.Errorf("could not push %s: %s", branch, lastLine(err.Error()))}
}

// branchFor is the branch the item's worktree was made on, as its stream log
// names it (`branch: <name>`, written once when the worktree is made), else
// the name the worktree would have: factory/<digits>-<slug>.
func branchFor(it factory.Item) string {
	if it.Stream != nil {
		for i := len(it.Stream.Log) - 1; i >= 0; i-- {
			t := strings.TrimSpace(it.Stream.Log[i].Text)
			if rest, ok := strings.CutPrefix(t, "branch:"); ok {
				if b := strings.TrimSpace(rest); b != "" {
					return b
				}
			}
		}
	}
	return itemBranch(it)
}

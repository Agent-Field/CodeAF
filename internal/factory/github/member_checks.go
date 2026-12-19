package github

import (
	"context"
	"errors"

	forge "github.com/Agent-Field/codeaf/internal/praf/github"
)

// CheckReader is the one read a person's GitHub access is lent for: a commit's
// check runs. The forge client answers it, reading that commit's statuses and check runs
// and nothing else; a hook must never return a reader with a wider reach.
type CheckReader interface {
	CheckRuns(ctx context.Context, owner, repo, sha string) (forge.CheckState, []forge.CheckRun, error)
}

// MemberChecks opens a CheckReader on the GitHub access of the person with
// handle (normalised, as [factory.Item.Person] gives it). A nil reader with a
// nil error means that person has no GitHub access.
type MemberChecks func(ctx context.Context, handle string) (CheckReader, error)

// SetMemberChecks lets the Source read check runs as a job's person when its
// own credential is refused them. Call it before the Source is used. Nil turns
// it off (the default: a personal factory keeps its own token).
func (s *Source) SetMemberChecks(open MemberChecks) { s.memberChecks = open }

// memberCheckRuns reads the head's check runs with the job's person's GitHub
// access, and only when the reader was refused them: refused must be a
// *forge.CheckAccessError with RunsDenied, and nothing is lent otherwise. Any
// failure along the way (no hook, no person, no access, a read that fails or
// is refused again) is ok=false, and the member error is swallowed so the
// reader's own refusal is the one the job reports. The person's token never
// leaves the reader: this returns check runs, not a credential.
func (s *Source) memberCheckRuns(ctx context.Context, owner, repo, sha, person string, refused error) (forge.CheckState, []forge.CheckRun, bool) {
	var access *forge.CheckAccessError
	if s.memberChecks == nil || person == "" || !errors.As(refused, &access) || !access.RunsDenied {
		return forge.ChecksNone, nil, false
	}
	reader, err := s.memberChecks(ctx, person)
	if err != nil || reader == nil {
		return forge.ChecksNone, nil, false
	}
	state, runs, err := reader.CheckRuns(ctx, owner, repo, sha)
	if err != nil {
		return forge.ChecksNone, nil, false
	}
	return state, runs, true
}

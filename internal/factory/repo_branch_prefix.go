package factory

import (
	"errors"
	"strings"
)

// MaxRepoBranchPrefix is the longest a repository's job branch prefix may be,
// without its slash.
const MaxRepoBranchPrefix = 32

// ErrRepoBranchPrefix refuses a prefix that is not one short lower-case segment.
var ErrRepoBranchPrefix = errors.New(`branch prefix is lower-case letters, digits and dashes (at most 32, not starting or ending with a dash), or "" for the default`)

// RepoBranchPrefix checks the start of every new job branch on one repository
// and answers it with its slash ("fx" and "fx/" are "fx/"); "" is the
// factory's default (the person's handle or factory/).
//
// It is ONE segment of lower-case letters, digits and dashes, which is
// narrower than git's ref-name rules on purpose: a worker that restarts finds
// a job's branch again from its log line only when the prefix is one such
// segment (run.recordedWorkBranch), so any wider prefix would lose the job's
// work on the next run.
func RepoBranchPrefix(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", nil
	}
	seg := strings.TrimSuffix(s, "/")
	if seg == "" || len(seg) > MaxRepoBranchPrefix || seg[0] == '-' || seg[len(seg)-1] == '-' {
		return "", ErrRepoBranchPrefix
	}
	for _, r := range seg {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return "", ErrRepoBranchPrefix
		}
	}
	return seg + "/", nil
}

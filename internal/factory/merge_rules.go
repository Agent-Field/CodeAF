package factory

import (
	"slices"
	"strings"
)

// MergeRule is one named condition under which a pipeline's auto-merge may
// merge by itself ("small and green", "docs merge by itself"). A RULE ONLY
// NARROWS: it is read after every fact auto-merge already needs has held, so
// no rule can merge what auto-merge alone would not. Every condition it sets
// must hold; a rule that sets none holds whenever auto-merge would.
type MergeRule struct {
	Name string `json:"name"`
	// MaxSize is the largest size the job may be: xs, s, m, l or xl. The
	// size is a person's size label, else the forge's measured diff; a job
	// with neither matches no rule that names one.
	MaxSize string `json:"max_size,omitempty"`
	// Paths are path rules (read as a protected path is) that must cover
	// every file the pull request changes at the head being merged. Files
	// not read for that head match no rule that names paths.
	Paths []string `json:"paths,omitempty"`
}

// MergeRuleNameMost is the longest rule name, in bytes, and MergeRulesMost
// how many rules one pipeline may name.
const (
	MergeRuleNameMost = 80
	MergeRulesMost    = 16
)

// MergeSizes are the sizes MaxSize reads, smallest first.
var MergeSizes = jobSizes

// IsZero is a policy that says nothing: auto-merge off, no method, no rules.
func (p MergePolicy) IsZero() bool {
	return !p.Auto && p.Method == "" && len(p.Rules) == 0
}

// matchingMergeRule is the first of rules whose every condition holds for it,
// and whether one does.
func matchingMergeRule(it Item, rules []MergeRule) (MergeRule, bool) {
	for _, r := range rules {
		if mergeRuleHolds(it, r) {
			return r, true
		}
	}
	return MergeRule{}, false
}

func mergeRuleHolds(it Item, r MergeRule) bool {
	if want := strings.ToLower(strings.TrimSpace(r.MaxSize)); want != "" {
		limit, size := slices.Index(jobSizes, want), slices.Index(jobSizes, mergeSize(it))
		if limit < 0 || size < 0 || size > limit {
			return false
		}
	}
	if len(r.Paths) > 0 {
		pr := it.PullRequest
		// A list cut short (more files changed than were listed) is not
		// every file, so it matches nothing.
		if pr == nil || pr.FilesHead == "" || !strings.EqualFold(pr.FilesHead, pr.HeadSHA) || len(pr.Files) == 0 || pr.FilesTotal > len(pr.Files) {
			return false
		}
		for _, f := range pr.Files {
			for _, path := range []string{f.Path, f.PreviousPath} {
				if path != "" && !slices.ContainsFunc(r.Paths, func(rule string) bool { return PathCovers(rule, path) }) {
					return false
				}
			}
		}
	}
	return true
}

// mergeSize is the size a merge rule reads, lower case: a person's size
// label, else the forge's measured diff. A model's read is not a fact a
// merge is decided on.
func mergeSize(it Item) string {
	if s := JobSize(it); s != "" {
		return strings.ToLower(s)
	}
	if it.Triage.SizeFrom == SizeFromDiff {
		if s := strings.ToLower(strings.TrimSpace(it.Triage.Size)); slices.Contains(jobSizes, s) {
			return s
		}
	}
	return ""
}

package session

import (
	"strconv"
	"strings"
)

// AppFileChange is one file a task's branch changed against the commit it
// was cut from, with the kind of change: added, changed, moved or deleted
// (the work account's own words, internal/exec's). From is the old path of a
// moved file.
type AppFileChange struct {
	Path    string
	From    string
	Change  string
	Added   int
	Removed int
}

// appBranchFacts are a task branch's facts for its page (W06): the branch it
// was cut from, how many commits it made, and what each file went through.
// They are read from git at the moment of the read, never stored, and are
// absent when the copy's record does not name both ends.
type appBranchFacts struct {
	Base    string
	Commits *int
	Files   []AppFileChange
}

// readAppBranchFacts reads what copy's branch did since it was cut. A record
// with no start commit or no branch, or a repository git cannot read, answers
// only what the record itself says.
func readAppBranchFacts(copy *TaskCopyRecord, branch string) appBranchFacts {
	if copy == nil {
		return appBranchFacts{}
	}
	out := appBranchFacts{Base: strings.TrimSpace(copy.Home)}
	base := firstNonBlank(copy.CheckBase, copy.HomeSha)
	tip := firstNonBlank(copy.Branch, branch)
	repo := firstNonBlank(copy.Root, copy.Dir)
	if base == "" || tip == "" || repo == "" {
		return out
	}
	if raw, err := git(repo, "rev-list", "--count", base+".."+tip, "--"); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			out.Commits = &n
		}
	}
	status, err := git(repo, "diff", "--name-status", "-M", "-z", base, tip, "--")
	if err != nil {
		return out
	}
	counts := map[string][2]int{}
	if raw, err := git(repo, "diff", "--numstat", "-M", "-z", base, tip, "--"); err == nil {
		counts = numstatCounts(raw)
	}
	out.Files = nameStatusChanges(status, counts)
	return out
}

// nameStatusChanges reads `git diff --name-status -M -z`: a status, then one
// path, or two for a rename or copy.
func nameStatusChanges(raw string, counts map[string][2]int) []AppFileChange {
	fields := strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
	var out []AppFileChange
	for i := 0; i < len(fields); i++ {
		status := fields[i]
		if status == "" || i+1 >= len(fields) {
			continue
		}
		f := AppFileChange{}
		switch status[0] {
		case 'A':
			f.Change = "added"
		case 'D':
			f.Change = "deleted"
		case 'R', 'C':
			if i+2 >= len(fields) {
				return out
			}
			f.Change, f.From = "moved", fields[i+1]
			i++
		default:
			f.Change = "changed"
		}
		i++
		f.Path = fields[i]
		c := counts[f.Path]
		f.Added, f.Removed = c[0], c[1]
		out = append(out, f)
	}
	return out
}

// numstatCounts reads `git diff --numstat -M -z` into lines added and removed
// per path (the new path of a rename). A binary file counts nothing.
func numstatCounts(raw string) map[string][2]int {
	out := map[string][2]int{}
	fields := strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(fields[i], "\t", 3)
		if len(parts) != 3 {
			continue
		}
		added, _ := strconv.Atoi(parts[0])
		removed, _ := strconv.Atoi(parts[1])
		path := parts[2]
		if path == "" && i+2 < len(fields) {
			// A rename: the old path, then the new one, follow.
			path = fields[i+2]
			i += 2
		}
		out[path] = [2]int{added, removed}
	}
	return out
}

package factory

import (
	"regexp"
	"strings"
)

// ── WHO AN APPROVAL WAITS ON ─────────────────────────────────────────────────
//
// An approve step (or any gate) waits on the job's person unless it names
// someone else: Stage.Who is "" for the job's person, "@handle" for one named
// person, or ApproverOperator for any of the factory's operators. The named
// approver answers the approval INSTEAD of the job's person, so a team can say
// "proof waits on the release owner". A solo factory has one person, who
// answers everything. Neither Auto nor the manager passes an approval that
// names someone other than the job's person: that person was asked by name.

// ApproverOperator is the role word for any of the factory's operators.
const ApproverOperator = "operator"

var approverHandle = regexp.MustCompile(`^@[a-z0-9](?:[a-z0-9-]{0,37}[a-z0-9])?$`)

// ApproverWord reads one approver word as it is kept: "" (the job's person),
// "@handle" lowercased, or operator. ok is false for anything else.
func ApproverWord(s string) (string, bool) {
	w := strings.ToLower(strings.TrimSpace(s))
	switch {
	case w == "" || w == ApproverOperator:
		return w, true
	case approverHandle.MatchString(w):
		return w, true
	}
	return "", false
}

// PathApprover is one per-path approver of an approve step: Who
// ([ApproverWord]) approves when the job's files touch Path, a path rule read
// as a protected path is ([PathCovers]).
type PathApprover struct {
	Path string `json:"path"`
	Who  string `json:"who"`
}

// ApproverFiles are the files an approval judges its per-path approvers by:
// the plan's files, and the pull request's change when its list is about
// its own head. Unknown files are no files, and the step's default applies.
func ApproverFiles(it Item) []string {
	files := append([]string(nil), PlanFilesOf(it)...)
	if pr := it.PullRequest; pr != nil && pr.FilesHead != "" && pr.FilesHead == pr.HeadSHA {
		for _, f := range pr.Files {
			files = append(files, f.Path)
			if f.PreviousPath != "" {
				files = append(files, f.PreviousPath)
			}
		}
	}
	return files
}

// StageApprover is who st waits on for it: THE MOST SPECIFIC PER-PATH
// APPROVER whose path covers one of the job's files ([ApproverFiles]), else
// the step's own Who. A path is more specific than another with more literal
// segments, then with a longer pattern; between equals the first listed wins.
// Who may answer for that approver is unchanged ([MayApprove]).
func StageApprover(it Item, st Stage) string {
	who, _ := StageApproverPath(it, st)
	return who
}

// StageApproverPath is [StageApprover] with the per-path rule that named the
// approver: that rule's path as the step lists it, "" when the step's own Who
// applies. The desk shows it beside the approver and never matches paths itself.
func StageApproverPath(it Item, st Stage) (who, path string) {
	if len(st.WhoPaths) == 0 {
		return st.Who, ""
	}
	files := ApproverFiles(it)
	best, bestScore := -1, [2]int{-1, -1}
	for i, rule := range st.WhoPaths {
		covered := false
		for _, f := range files {
			if PathCovers(rule.Path, f) {
				covered = true
				break
			}
		}
		if !covered {
			continue
		}
		if score := pathSpecificity(rule.Path); score[0] > bestScore[0] || (score[0] == bestScore[0] && score[1] > bestScore[1]) {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return st.Who, ""
	}
	return st.WhoPaths[best].Who, st.WhoPaths[best].Path
}

// pathSpecificity is a path rule's literal segment count and its length.
func pathSpecificity(rule string) [2]int {
	literal := 0
	for _, seg := range splitGlobPath(rule) {
		if !strings.ContainsAny(seg, "*?[") {
			literal++
		}
	}
	return [2]int{literal, len(strings.TrimSpace(rule))}
}

// WaitingApprover is who the approval an item waits at is for, by its stage's
// Who: "" when it waits on the job's person, or is not waiting at an approval.
// A landed job's proof is approved by whom its last approve step names, since
// an approve step with nothing after it is the landing.
func WaitingApprover(it Item) string {
	who, _ := WaitingApproverPath(it)
	return who
}

// WaitingApproverPath is [WaitingApprover] with the per-path rule that named
// the approver ([StageApproverPath]): "" when the step's own Who applies.
func WaitingApproverPath(it Item) (who, path string) {
	if it.State == StateLanded {
		for i := len(it.Stages) - 1; i >= 0; i-- {
			if it.Stages[i].On {
				if IsApprove(it.Stages[i]) {
					return StageApproverPath(it, it.Stages[i])
				}
				return "", ""
			}
		}
		return "", ""
	}
	if it.QKind != QKindApprove || it.Stream == nil {
		return "", ""
	}
	cur := it.Stream.Cur
	if cur < 0 || cur >= len(it.Stream.Phases) {
		return "", ""
	}
	name := it.Stream.Phases[cur].Name
	if i := StageIndex(it.Stages, name); i >= 0 && IsApprove(it.Stages[i]) {
		return StageApproverPath(it, it.Stages[i])
	}
	return "", ""
}

// NamesOtherApprover says whether the approval an item waits at is for
// someone other than the job's person: a named person who is not them, or the
// operators. Auto and the manager leave such an approval to that person.
func NamesOtherApprover(it Item) bool {
	who := WaitingApprover(it)
	return who != "" && NormalizeHandle(who) != it.Person()
}

// MayApprove says whether a caller may answer the approval an item waits at:
// the named approver when one is named (any operator for the role), else the
// job's person (anyone while it has none).
func MayApprove(it Item, handle string, operator bool) bool {
	switch who := WaitingApprover(it); {
	case who == ApproverOperator:
		return operator
	case who != "":
		return NormalizeHandle(handle) == NormalizeHandle(who)
	}
	return it.Person() == "" || NormalizeHandle(handle) == it.Person()
}

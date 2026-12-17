package factory

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var reportedTestTotals = regexp.MustCompile(`(?i)\b(?:all\s+)?[0-9]+\+?\s+(?:(?:named|retrieval|package)\s+)*(?:tests?|outcomes?)\s+(?:pass(?:ed)?|are\s+passing)\b`)

func publicationSentence(s string) string {
	s = reportedTestTotals.ReplaceAllString(s, "tests passed")
	s = strings.Join(strings.Fields(s), " ")
	// Keep complete sentences; never publish a mid-sentence slice of stage output.
	if len(s) > 650 {
		end := strings.LastIndexAny(s[:650], ".!?")
		if end < 0 {
			return ""
		}
		s = s[:end+1]
	}
	return s
}

// repoRelative is s as whoever reads the pull request sees it: the job's work
// folder ([WorkFolderName]) under any absolute path is spelled from the
// repository it holds. `cd <abs>/<folder> && ` goes away, since the command
// runs at the repository root; `<abs>/<folder>/` goes away, so a command run
// in a package reads `cd sdk/go && go test`; and a bare `<abs>/<folder>` is
// `.`. A path that does not end in this job's folder (`agentfield-11845`) is
// kept as it is.
func repoRelative(it Item, s string) string {
	folder := regexp.QuoteMeta(WorkFolderName(it))
	abs := `(?:/[^\s/"\x27]+)+/` + folder
	s = regexp.MustCompile(`cd `+abs+`/? && `).ReplaceAllString(s, "")
	s = regexp.MustCompile(abs+`/`).ReplaceAllString(s, "")
	return regexp.MustCompile(abs+`([^A-Za-z0-9_-]|$)`).ReplaceAllString(s, ".$1")
}

// PublishBody is shared by the pre-publish preview and the actual GitHub write.
func PublishBody(it Item, trailer string) string {
	var b strings.Builder
	b.WriteString("## Changes\n\n")
	var summaries []string
	var commands []string
	lastOutcome := map[string]string{}
	var finalSummary []string
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			if ph.State == PhaseSkipped || ph.Result == nil {
				continue
			}
			if len(ph.Result.PublishSummary) > 0 {
				finalSummary = ph.Result.PublishSummary
			}
			if ph.Name == "write" || ph.Name == "review" || IsCIRepairStage(Stage{Name: ph.Name}) {
				for _, para := range strings.Split(ph.Result.Output, "\n\n") {
					text := publicationSentence(para)
					lower := strings.ToLower(text)
					if text == "" || strings.HasPrefix(lower, "#") || strings.HasPrefix(lower, "measured tests:") || (ph.Name == "review" && !strings.Contains(lower, "fixed")) {
						continue
					}
					summaries = append(summaries, text)
					break
				}
			}
			if ph.Name == "proof" || IsCIRepairStage(Stage{Name: ph.Name}) {
				for _, note := range ph.Result.Notes {
					raw, ok := strings.CutPrefix(note, "Command receipt: ")
					if !ok {
						continue
					}
					var receipt struct {
						Command string `json:"command"`
						Outcome string `json:"outcome"`
					}
					if json.Unmarshal([]byte(raw), &receipt) == nil {
						command := repoRelative(it, strings.Join(strings.Fields(receipt.Command), " "))
						if len(command) <= 500 {
							commands = append(commands, command)
							lastOutcome[command] = receipt.Outcome
						}
					}
				}
			}
		}
	}
	if len(finalSummary) > 0 {
		summaries = nil
		for _, line := range finalSummary {
			if text := publicationSentence(line); text != "" {
				summaries = append(summaries, text)
			}
		}
	}
	if len(summaries) == 0 {
		summaries = []string{it.Title}
	}
	if len(summaries) > 3 {
		summaries = append(summaries[:2], summaries[len(summaries)-1])
	}
	for _, s := range summaries {
		fmt.Fprintf(&b, "- %s\n", repoRelative(it, s))
	}
	if it.Change != nil && it.Change.Stat != nil {
		fmt.Fprintf(&b, "- Final change: %d files, +%d/−%d.\n", it.Change.Stat.Files, it.Change.Stat.Added, it.Change.Stat.Removed)
	}
	if it.Kind == KindIssue && it.Num > 0 {
		fmt.Fprintf(&b, "\nCloses #%d.\n", it.Num)
	}
	b.WriteString("\n## Validation\n\n")
	b.WriteString(SkippedValidation(it))
	b.WriteString(AcceptedValidation(it))
	acceptedClaims := make(map[string]bool)
	for _, claim := range it.Proof {
		text, by := repoRelative(it, publicationSentence(claim.Text)), findingAcceptedBy(it, OverrideProof, claim)
		if text != "" && !acceptedClaims[text] && by != "" {
			acceptedClaims[text] = true
			fmt.Fprintf(&b, "- Unproven claim %s: %s\n", AcceptedByWords(by), text)
		}
	}
	seen := map[string]bool{}
	for _, cmd := range commands {
		if seen[cmd] || lastOutcome[cmd] != "passed" {
			continue
		}
		seen[cmd] = true
		fmt.Fprintf(&b, "- Passed locally: `%s`.\n", strings.ReplaceAll(cmd, "`", "'"))
		if len(seen) >= 3 {
			break
		}
	}
	for _, limit := range Limitations(it) {
		fmt.Fprintf(&b, "- Not checked here: %s\n", limit)
	}
	claims := append(append([]Claim(nil), it.Proof...), it.Policy...)
	shown := 0
	for _, cl := range claims {
		if cl.OK {
			shown++
		}
	}
	fmt.Fprintf(&b, "- Proof · %d of %d claims shown locally. GitHub CI is checked after publishing.\n", shown, len(claims))
	listed := 0
	for _, cl := range claims {
		text := repoRelative(it, publicationSentence(cl.Text))
		lower := strings.ToLower(text)
		if !cl.OK || text == "" || strings.Contains(lower, "pre-change") || strings.Contains(lower, "before the change") || strings.Contains(lower, "baseline") {
			continue
		}
		if seen[lower] {
			continue
		}
		seen[lower] = true
		fmt.Fprintf(&b, "- ✓ %s\n", text)
		listed++
		if listed >= 3 {
			break
		}
	}
	b.WriteString("\nby codeaf factory")
	if trailer != "" {
		b.WriteString("\n\n" + trailer)
	}
	return PublicText(b.String())
}

// AcceptedValidation names, for whoever reviews the pull request, every
// shortfall accepted on the way: the step, and each check that was
// still failing or each reason it fell short. Empty when nothing was accepted.
func AcceptedValidation(it Item) string {
	var b strings.Builder
	for _, s := range AcceptedSteps(it) {
		fmt.Fprintf(&b, "- %s: %s as it stands, with these unresolved:\n", s.Step, AcceptedByWords(s.By))
		for i, w := range s.What {
			if i == acceptedListMost {
				fmt.Fprintf(&b, "  - and %d more\n", len(s.What)-i)
				break
			}
			fmt.Fprintf(&b, "  - `%s`\n", strings.ReplaceAll(publicAccepted(it, w), "`", "'"))
		}
	}
	return b.String()
}

// acceptedListMost is how many accepted shortfalls one step lists.
const acceptedListMost = 8

var acceptedCheckDir = regexp.MustCompile(` \(in ([^)]*)\)`)

// publicAccepted is an accepted shortfall as a stranger reads it: the check's
// own words without the machine's checkout path or shell quoting. A check run
// in a folder of the repository keeps that folder ("go test ./... (in
// examples/go_agent_nodes)"), so it can't read as the repository's whole
// suite; one run at the root, or anywhere outside the job's checkout, names
// none.
func publicAccepted(it Item, w string) string {
	w = acceptedCheckDir.ReplaceAllStringFunc(w, func(m string) string {
		dir := repoRelative(it, acceptedCheckDir.FindStringSubmatch(m)[1])
		if dir == "" || dir == "." || strings.HasPrefix(dir, "/") {
			return ""
		}
		return " (in " + dir + ")"
	})
	w = strings.ReplaceAll(w, "'", "")
	if r := []rune(w); len(r) > 300 {
		w = string(r[:300]) + "…"
	}
	return strings.TrimSpace(w)
}

// SkippedValidation is shared by post stages and the publication preview.
func SkippedValidation(it Item) string {
	var b strings.Builder
	if it.Stream != nil {
		for _, ph := range it.Stream.Phases {
			if ph.State == PhaseSkipped {
				fmt.Fprintf(&b, "- %s: skipped · %s\n", ph.Name, publicationSentence(ph.SkipReason))
			}
		}
	}
	if PublishedAnyway(it) {
		person := "a person"
		if approverHandle.MatchString("@" + strings.ToLower(it.PublishAnyway.DecidedBy)) {
			person = "@" + it.PublishAnyway.DecidedBy
		}
		fmt.Fprintf(&b, "- Published anyway by %s at %s; skipped checks remain unmeasured.\n", person, it.PublishAnyway.At.UTC().Format("2006-01-02T15:04:05Z"))
	}
	return b.String()
}

// AcceptedByWords says who took a step or claim as it stands, as the pull
// request reads it: `accepted by the owner`, `accepted by the manager`, or
// `accepted in Auto mode`.
func AcceptedByWords(by string) string {
	if by == AcceptedByAuto {
		return "accepted in Auto mode"
	}
	return "accepted by the " + by
}

// LimitationPrefix opens a step's note that says what it could not check
// here, and why ([StageResult.Limitations]).
const LimitationPrefix = "Not checked here:"

// limitationsMost bounds the limitations a PR lists.
const limitationsMost = 5

// Limitations are what the job's steps said they could not check here
// ([StageResult.Limitations]), each once, in the order first said, at most
// [limitationsMost]. A step that ran again says what it could not check
// again, so only each step's latest result counts.
func Limitations(it Item) []string {
	if it.Stream == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, ph := range it.Stream.Phases {
		if ph.State == PhaseSkipped || ph.Result == nil {
			continue
		}
		for _, limit := range ph.Result.Limitations {
			text := publicationSentence(limit)
			key := strings.ToLower(strings.TrimRight(text, ".!? "))
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, asSentence(text))
			if len(out) == limitationsMost {
				return out
			}
		}
	}
	return out
}

// asSentence opens text with a capital and closes it with a full stop when it
// has neither.
func asSentence(text string) string {
	if r, size := utf8.DecodeRuneInString(text); unicode.IsLower(r) {
		text = string(unicode.ToUpper(r)) + text[size:]
	}
	if !strings.HasSuffix(text, ".") && !strings.HasSuffix(text, "!") && !strings.HasSuffix(text, "?") {
		text += "."
	}
	return text
}

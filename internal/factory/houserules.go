package factory

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// ── THE FACTORY'S OWN RULES ─────────────────────────────────────────────────
//
// A repository's rules live in its `.codeaf/factory.yaml` and travel with its
// code. HouseRules are the rules a person gives THE FACTORY, for every
// repository it watches: "don't touch auth without checking with me" said
// once, not copied into every repository. They are kept by the factory that
// serves the floor (the store beside its runner settings), so on a team they
// are the team's and live on the shared server, never on one person's machine.
//
// THEY ONLY EVER ADD. A house rule is merged into each repository's file the
// way the personal file is ([pipeline.WithHouseRules]): it can add a sentence a
// step must follow, a thing to ask about before a job starts, or a protected
// path (an ask-first `touch <path>`, or a never line, its kept alias). It can
// never take away anything the repository says.
//
// Rules are what every step is told (the brief's rules paragraph) and what code
// applies where it recognises the sentence (internal/factory/run's policy).
// AskFirst and Never are read before a job starts, exactly as the repository's
// own `start.ask_first` and `start.never` are.
type HouseRules struct {
	Rules    []string `json:"rules"`
	AskFirst []string `json:"ask_first"`
	Never    []string `json:"never"`
	// Adapt is how much a job's plan may reshape its steps on every
	// repository ([AdaptMode]): "" says nothing (each repository's own word
	// stands), ask makes a person ratify every reshaped plan, fixed lets
	// only a person change the steps. Like the rest it only tightens: a
	// repository that says fixed stays fixed.
	Adapt AdaptMode `json:"adapt,omitempty"`
	// StartOnItsOwn is a SETTING, not a rule: the factory starts an issue
	// by itself when it carries one of StartLabels (or its repository's own
	// `start.labels`) and clears every rule; anything a rule flags waits for
	// a person ("Approval needed: start · …"). Off unless a person turned it
	// on. A factory that runs on a person's own machine runs no start rules
	// at all while it is off; a team server runs its repositories' own start
	// labels either way, and adds StartLabels only while it is on.
	StartOnItsOwn bool `json:"start_on_its_own,omitempty"`
	// StartLabels are the labels that let an issue start on its own, for
	// every repository, beside each repository's own. They count only while
	// StartOnItsOwn is on, and they are the one thing here that lets more
	// work start rather than less: turning the switch on is that consent.
	StartLabels []string `json:"start_labels,omitempty"`
	// Approver is who an approve step that names nobody waits on, on every
	// repository ([ApproverWord]: "@handle" or operator); "" leaves such a
	// step to the job's person. A step's own who and per-path approvers
	// stand ([StageApprover]).
	Approver string `json:"approver,omitempty"`
	// Pass is the loosest pass any approve step may have ([PassWord]):
	// person, or `manager when <condition>`; "" says nothing. A stricter
	// step stays stricter ([StricterPass]).
	Pass string `json:"pass,omitempty"`
	// StepPass says who passes a review, test or proof step, by its kind
	// ([PassStepKind]): person, or `manager when <condition>`. The job then
	// holds right after each such step at an approve step with that pass
	// ([WithHouseApprovals]); a kind it does not name is passed by its own
	// until rule, as before.
	StepPass map[string]string `json:"step_pass,omitempty"`
	// Approvers is who a person step that names nobody waits on, by step
	// name, with "*" for every such step ([ApproverWord]: "@handle" or
	// operator). An approve step or a gate a repository left to the job's
	// person waits instead on the approver named here. IT ONLY TIGHTENS: a
	// step that names its own approver keeps it, no person step is added or
	// removed, and a named approver is one neither Auto nor the manager
	// passes for.
	Approvers map[string]string `json:"approvers,omitempty"`
	// AtBudget is what a job does when its spend reaches its budget, on every
	// repository: "" asks (raise the cap, or stop), [AtBudgetStop] stops it
	// without asking. It only tightens: stop never spends more than ask.
	AtBudget string `json:"at_budget,omitempty"`
	// Merge are the factory's conditions on merging by itself
	// ([MergeConditions]). Like the rules they only tighten: they hold an
	// automatic merge a repository's pipeline turned on, never turn one on,
	// and never bind a person pressing Merge. Nil says nothing.
	Merge *MergeConditions `json:"merge,omitempty"`
}

// MergeConditions are what the factory asks of every automatic merge, on
// every repository, beside what [MergeGate] already asks. Off keeps
// auto-merge off everywhere; Approvals is how many trusted approving reviews
// it waits for, Checks how many passing checks (the gate already waits for
// one), and MaxFiles the most changed files it takes. Zero asks nothing.
type MergeConditions struct {
	Off       bool `json:"off,omitempty"`
	Approvals int  `json:"approvals,omitempty"`
	Checks    int  `json:"checks,omitempty"`
	MaxFiles  int  `json:"max_files,omitempty"`
}

// The bounds on [MergeConditions].
const (
	MergeApprovalsMost = 10
	MergeChecksMost    = 100
	MergeFilesMost     = 10000
)

func (c MergeConditions) clean() (*MergeConditions, error) {
	for _, b := range []struct {
		name    string
		n, most int
	}{{"approvals", c.Approvals, MergeApprovalsMost}, {"checks", c.Checks, MergeChecksMost}, {"max_files", c.MaxFiles, MergeFilesMost}} {
		if b.n < 0 || b.n > b.most {
			return nil, fmt.Errorf("merge %s is a whole number from 0 to %d", b.name, b.most)
		}
	}
	if c == (MergeConditions{}) {
		return nil, nil
	}
	return &c, nil
}

// HouseApproversAll is the Approvers key for every person step that names
// nobody and has no key of its own.
const HouseApproversAll = "*"

// The words AtBudget takes. "ask" is the default and is kept as "".
const (
	AtBudgetAsk  = "ask"
	AtBudgetStop = "stop"
)

// RulesChange is the last write of the factory's rules: the GitHub login of
// the person who made it and when. Rules that were never written carry
// neither field.
type RulesChange struct {
	ChangedBy string     `json:"changed_by,omitempty"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
}

// KeptRules are the factory's rules as it keeps them, with their last change.
type KeptRules struct {
	HouseRules
	RulesChange
}

// HouseRulesMost is how many lines one list may hold, and HouseRuleLongest how
// long one line may be, in characters. They bound what every step's brief
// carries; a rule longer than a sentence is a document, and belongs in the
// repository.
const (
	HouseRulesMost   = 40
	HouseRuleLongest = 300
)

// Empty says the factory has no rules of its own.
func (h HouseRules) Empty() bool {
	return len(h.Rules) == 0 && len(h.AskFirst) == 0 && len(h.Never) == 0 && h.Adapt == "" && !h.StartOnItsOwn && len(h.StartLabels) == 0 &&
		h.Approver == "" && h.Pass == "" && len(h.StepPass) == 0 && len(h.Approvers) == 0 && h.AtBudget == "" && h.Merge == nil
}

// Clean is h with every line trimmed, blank and repeated lines (ignoring case)
// dropped, and nil lists made empty, so a saved file and the wire always say
// `[]` rather than nothing. It refuses a list that is too long and a line that
// is too long, holds a line break or a control character: a rule is one line,
// and the brief quotes it as one.
func (h HouseRules) Clean() (HouseRules, error) {
	var err error
	if h.Rules, err = cleanRuleList("rules", h.Rules); err != nil {
		return HouseRules{}, err
	}
	if h.AskFirst, err = cleanRuleList("ask first", h.AskFirst); err != nil {
		return HouseRules{}, err
	}
	if h.Never, err = cleanRuleList("never", h.Never); err != nil {
		return HouseRules{}, err
	}
	labels, err := cleanRuleList("start label", h.StartLabels)
	if err != nil {
		return HouseRules{}, err
	}
	h.StartLabels = nil
	if len(labels) > 0 {
		h.StartLabels = labels
	}
	if h.Approvers, err = cleanHouseApprovers(h.Approvers); err != nil {
		return HouseRules{}, err
	}
	switch h.Adapt {
	case "", AdaptFree, AdaptAsk, AdaptFixed:
	default:
		return HouseRules{}, fmt.Errorf("adapt is adapt, ask or fixed")
	}
	var ok bool
	if h.Approver, ok = ApproverWord(h.Approver); !ok {
		return HouseRules{}, fmt.Errorf("approver is @handle or operator")
	}
	if h.Pass, ok = PassWord(h.Pass); !ok {
		return HouseRules{}, fmt.Errorf("pass is person, manager or manager when <condition>")
	}
	// The manager passing is what every step already allows: saying it adds
	// nothing, so it is kept as nothing.
	if h.Pass == PassManager {
		h.Pass = ""
	}
	if h.StepPass, err = cleanStepPass(h.StepPass); err != nil {
		return HouseRules{}, err
	}
	switch h.AtBudget = strings.ToLower(strings.TrimSpace(h.AtBudget)); h.AtBudget {
	case "", AtBudgetAsk:
		h.AtBudget = ""
	case AtBudgetStop:
	default:
		return HouseRules{}, fmt.Errorf("at_budget is ask or stop")
	}
	if h.Merge != nil {
		if h.Merge, err = h.Merge.clean(); err != nil {
			return HouseRules{}, err
		}
	}
	return h, nil
}

// cleanHouseApprovers keys each approver by a step name (lowercased) or "*",
// keeps each word as [ApproverWord] keeps it, and drops an empty word, which
// would say only what a step that names nobody already says. Nothing left is
// nil, so the wire omits it.
func cleanHouseApprovers(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for key, word := range in {
		key = strings.ToLower(strings.TrimSpace(key))
		if key != HouseApproversAll && !houseStepName(key) {
			return nil, fmt.Errorf("each approver is keyed by a step name or *")
		}
		w, ok := ApproverWord(word)
		if !ok {
			return nil, fmt.Errorf("each approver is @handle or operator")
		}
		if w == "" {
			continue
		}
		out[key] = w
	}
	if len(out) > HouseRulesMost {
		return nil, fmt.Errorf("the approvers list holds at most %d steps", HouseRulesMost)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// houseStepName is a step name as a pipeline file spells one: 2 to 32
// lowercase letters, digits and inner hyphens.
func houseStepName(name string) bool {
	if len(name) < 2 || len(name) > 32 {
		return false
	}
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '-' && i > 0 && i < len(name)-1:
		default:
			return false
		}
	}
	return true
}

func cleanRuleList(name string, in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, line := range in {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !utf8.ValidString(line) || utf8.RuneCountInString(line) > HouseRuleLongest {
			return nil, fmt.Errorf("each %s line must be one sentence of at most %d characters", name, HouseRuleLongest)
		}
		for _, r := range line {
			if unicode.IsControl(r) || r == utf8.RuneError {
				return nil, fmt.Errorf("each %s line must be one line of plain text", name)
			}
		}
		key := strings.ToLower(line)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, line)
	}
	if len(out) > HouseRulesMost {
		return nil, fmt.Errorf("the %s list holds at most %d lines", name, HouseRulesMost)
	}
	return out, nil
}

// StartRules are what a job asks a person about (a repository's
// `start.ask_first` and `start.never`, with the factory's own added; a never
// line is kept for older files and is a protected path exactly like an
// ask-first `touch <path>`), stamped on the job when it is started so its plan can be checked
// against them wherever it runs ([Item.StartRules]).
type StartRules struct {
	AskFirst []string `json:"ask_first"`
	Never    []string `json:"never"`
	// Unread says the repository's own rules could not be read when the job
	// started, so the lines above may lack its own: the approval after its
	// plan is then always a person's.
	Unread bool `json:"unread,omitempty"`
	// UnreadWhy names the repository file and a safe diagnostic for a person
	// to fix; it never carries a raw read error.
	UnreadWhy  string `json:"unread_why,omitempty"`
	UnreadFile string `json:"unread_file,omitempty"`
	UnreadLine int    `json:"unread_line,omitempty"`
	// Pending says the read waits for the repository to reach this computer:
	// nothing could be asked at the start. Unread stays set, so the plan holds
	// if the read never happens; the runner reads again after the clone, before
	// the first model call.
	Pending bool `json:"pending,omitempty"`
	// NoFile says the repository was read and has no pipeline file, so the job
	// runs on the default rules. It is a plain fact and holds nothing.
	NoFile bool `json:"no_file,omitempty"`
}

// StartRulesUnreadHold is the hold a plan gets when its job started with the
// repository's rules unread ([StartRules.Unread]).
const StartRulesUnreadHold = "ask first · the repository's rules could not be read"

// PlanNoFiles ends the hold a plan gets when it has no checkable file list
// ([PlanFilesOf]) under a protected path: `protected · auth/, infra/ ·
// the plan names no files`, the protected paths in force where a match's
// path goes, so the hold says what the files could not be checked against.
// A hold saved before the paths were kept is the head and these words alone.
const PlanNoFiles = "the plan names no files"

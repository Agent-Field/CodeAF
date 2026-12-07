package serve

import (
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
	"github.com/Agent-Field/codeaf/internal/factory/record"
)

// errRulesMoved refuses a write whose reader's copy is no longer what the
// factory keeps.
var errRulesMoved = errors.New("the factory's rules changed since they were read")

// houseRulesBody is the whole PUT /v1/rules body. EVERY LIST IS REQUIRED, so a
// client that meant to change one list and sent only that one cannot wipe the
// other two by leaving them out; an empty list is said with `[]`.
type houseRulesBody struct {
	Rules    *[]string `json:"rules"`
	AskFirst *[]string `json:"ask_first"`
	Never    *[]string `json:"never"`
	// Adapt is optional: omitted keeps the factory's word as it is, and ""
	// says the factory has none.
	Adapt *factory.AdaptMode `json:"adapt"`
	// StartOnItsOwn and StartLabels are optional too: omitted keeps what the
	// factory has.
	StartOnItsOwn *bool     `json:"start_on_its_own"`
	StartLabels   *[]string `json:"start_labels"`
	// Approver and Pass are optional: omitted keeps what the factory has,
	// and "" says the factory has none.
	Approver *string `json:"approver"`
	Pass     *string `json:"pass"`
	// StepPass is optional: omitted keeps what the factory has, and {}
	// says the factory has none.
	StepPass *map[string]string `json:"step_pass"`
	// Approvers is optional too: omitted keeps the factory's default
	// approvers, and {} clears them.
	Approvers *map[string]string `json:"approvers"`
	// AtBudget is optional: omitted keeps the factory's word.
	AtBudget *string `json:"at_budget"`
	// Merge is optional: omitted keeps the factory's merge conditions, and
	// `{}` clears them.
	Merge *factory.MergeConditions `json:"merge"`
	// Expect is the rules as the writer last read them. When it is sent and
	// the factory keeps anything else, NOTHING IS WRITTEN: two views that
	// each read the rules cannot quietly undo each other's change.
	Expect *factory.HouseRules `json:"expect"`
}

// houseRules answers and replaces the factory's own rules
// ([factory.HouseRules]): GET for anyone who may read this factory, PUT for
// its operator only, because a rule binds every repository and every person's
// work on it. On a solo factory the one person is its operator.
//
// A PUT replaces all three lists at once and answers what was saved, cleaned
// (trimmed, repeats dropped). One that sends `expect` is refused with 409 when
// the rules changed after the writer read them. Every refusal before the save carries the phase
// marker (phase.go), so a client knows it changed nothing.
//
// Both answers carry changed_by and changed_at, who made the last save and
// when; rules that were never saved carry neither.
func (h *Handler) houseRules(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.config.Store != nil) {
		return
	}
	if r.Method == http.MethodGet {
		rules, err := h.config.Store.KeptHouseRules()
		if h.failed(w, err) {
			return
		}
		h.write(w, 200, rules)
		return
	}
	if !h.requireOperator(w, r) {
		return
	}
	var body houseRulesBody
	if !h.decode(w, r, &body, false) {
		return
	}
	if body.Rules == nil || body.AskFirst == nil || body.Never == nil {
		h.fail(w, http.StatusUnprocessableEntity, "rules, ask_first and never are all required; send [] for an empty list")
		return
	}
	next := factory.HouseRules{Rules: *body.Rules, AskFirst: *body.AskFirst, Never: *body.Never}
	if body.Adapt != nil {
		next.Adapt = *body.Adapt
	}
	if body.StartOnItsOwn != nil {
		next.StartOnItsOwn = *body.StartOnItsOwn
	}
	if body.StartLabels != nil {
		next.StartLabels = *body.StartLabels
	}
	if body.Approver != nil {
		next.Approver = *body.Approver
	}
	if body.Pass != nil {
		next.Pass = *body.Pass
	}
	if body.StepPass != nil {
		next.StepPass = *body.StepPass
	}
	if body.Approvers != nil {
		next.Approvers = *body.Approvers
	}
	if body.AtBudget != nil {
		next.AtBudget = *body.AtBudget
	}
	if body.Merge != nil {
		merge := *body.Merge
		next.Merge = &merge
	}
	if _, err := next.Clean(); err != nil {
		h.fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	var expect *factory.HouseRules
	if body.Expect != nil {
		clean, err := body.Expect.Clean()
		if err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "expect: "+err.Error())
			return
		}
		expect = &clean
	}
	clearPhase(w)
	by := h.rulesChange(r)
	wasStop := false
	saved, err := h.config.Store.ChangeHouseRules(by, func(cur *factory.HouseRules) error {
		if expect != nil && !sameRules(*expect, *cur) {
			return errRulesMoved
		}
		was := *cur
		wasStop = was.AtBudget == factory.AtBudgetStop
		*cur = next
		if body.Adapt == nil {
			cur.Adapt = was.Adapt
		}
		if body.StartOnItsOwn == nil {
			cur.StartOnItsOwn = was.StartOnItsOwn
		}
		if body.StartLabels == nil {
			cur.StartLabels = was.StartLabels
		}
		if body.Approver == nil {
			cur.Approver = was.Approver
		}
		if body.Pass == nil {
			cur.Pass = was.Pass
		}
		if body.StepPass == nil {
			cur.StepPass = was.StepPass
		}
		if body.Approvers == nil {
			cur.Approvers = was.Approvers
		}
		if body.AtBudget == nil {
			cur.AtBudget = was.AtBudget
		}
		if body.Merge == nil {
			cur.Merge = was.Merge
		}
		return nil
	})
	if errors.Is(err, errRulesMoved) {
		// Refused before anything was written: again a proven no-write.
		w.Header().Set(api.PhaseHeader, api.PhasePreMutation)
		h.fail(w, http.StatusConflict, errRulesMoved.Error()+"; read them again, then make the change")
		return
	}
	if h.failed(w, err) {
		return
	}
	h.recordOrg(r, record.RulesChanged, "changed rules", orgObjectFactory, "")
	reply := rulesSetReply{KeptRules: factory.KeptRules{HouseRules: saved, RulesChange: by}}
	// AT_BUDGET TURNED TO STOP SETTLES THE JOBS ALREADY ASKING: a job parked
	// on the cap question is stopped as the rule stops one that reaches its
	// budget, in this request, so no question is left standing that the
	// factory would no longer ask. The rules are saved either way; a settle
	// that fails leaves the rest to the job's next report or pull.
	if saved.AtBudget == factory.AtBudgetStop && !wasStop && h.workers != nil && h.workers.desk != nil {
		n, _ := lease.NewDoors(h.workers.desk).SettleAtBudgetStop()
		reply.StoppedJobs = &n
	}
	h.write(w, 200, reply)
}

// rulesSetReply is a PUT's answer: the rules as saved and, when the save
// turned at_budget to stop, how many jobs waiting on the cap question it
// stopped (stopped_jobs, 0 included). Any other save carries no count.
type rulesSetReply struct {
	factory.KeptRules
	StoppedJobs *int `json:"stopped_jobs,omitempty"`
}

// rulesChange is the change a write of the rules records: the factory's
// operator, the only one who may write them, whichever credential they used and
// whoever the host is signed in to GitHub as, and the time of the write to the
// second.
func (h *Handler) rulesChange(r *http.Request) factory.RulesChange {
	at := h.clock().UTC().Truncate(time.Second)
	return factory.RulesChange{ChangedBy: factory.NormalizeHandle(h.operatorLogin(r)), ChangedAt: &at}
}

// sameRules says whether a writer's read is what the factory keeps. The adapt
// word "adapt" asks nothing more than saying none does (the factory's word only
// tightens), so the two are the same read: a client that shows them as one
// choice is not refused for it.
func sameRules(a, b factory.HouseRules) bool {
	for _, h := range []*factory.HouseRules{&a, &b} {
		if h.Adapt == factory.AdaptFree {
			h.Adapt = ""
		}
	}
	return reflect.DeepEqual(a, b)
}

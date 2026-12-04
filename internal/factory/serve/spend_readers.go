package serve

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// ── WHO READS WHAT THE WHOLE ORGANIZATION SPENDS ───────────────────────────
//
// ONE RULE, ASKED IN ONE PLACE. What the whole organization spends is read
// by its administrators and by nobody else: the operator, and every member
// the operator or another administrator named an administrator
// (people_role.go). An ordinary member is refused, or is answered only their
// own rows where the read keeps rows by person.
//
// Every read of organization-wide spend asks readsOrgSpend:
//
//	GET /v1/spend/repos, /v1/spend/models   an organization's reports by repository and by model
//	GET /v1/phone/spend/repos               the same report, by a phone
//	GET /v1/phone/spend/today               scope "all"; anyone else reads the day of their own jobs
//	GET /v1/factory/spend, /spend/top,
//	    /spend/jobs/{job}                   scope "all"; anyone else reads the jobs they started
//	GET /v1/org/spend/ledger                everyone's rows; anyone else reads their own
//	GET /v1/myspace/totals                  what each person's space spent
//	GET /v1/spending                        week_spent_usd
//	GET /v1/org/limits, /v1/org/monthly-cap the month's spend beside the cap
//
// so one person never meets two answers about the same money. "Their own" is
// one rule too: a job's spend is the person's that jobPerson names
// (org_spend_ledger.go), on the ledger and on a phone alike, which is who the
// Factory meter records as having started it. Reading is all
// the rule gives: every limit, cap and policy is still saved by the operator
// alone, and a team's or a project's own spend keeps its own readers.

// orgSpendReadersOnly refuses a member who asks for the whole organization's
// spend. It names no repository, folder, person or amount.
const orgSpendReadersOnly = "only the organization's administrators read what the whole organization spends"

// readsOrgSpend says the caller is the operator or a member named an
// administrator.
func (h *Handler) readsOrgSpend(r *http.Request) bool {
	if h.isOperator(r) {
		return true
	}
	handle, err := h.callerHandle(r)
	return err == nil && h.isStoredAdmin(factory.NormalizeHandle(handle))
}

// requireOrgSpendReader answers 403 to anyone readsOrgSpend refuses.
func (h *Handler) requireOrgSpendReader(w http.ResponseWriter, r *http.Request) bool {
	if h.readsOrgSpend(r) {
		return true
	}
	h.fail(w, http.StatusForbidden, orgSpendReadersOnly)
	return false
}

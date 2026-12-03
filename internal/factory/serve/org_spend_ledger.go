package serve

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// orgSpendLedger is GET /v1/org/spend/ledger (D2-S03): the month's spending
// in the organization by person and by job. An administrator (the operator
// or a member named one) reads everyone's rows, by the one rule every
// organization-wide spend read asks (spend_readers.go); anyone else reads
// only their own. It reads
// the same receipts the monthly caps count, and each Factory job's spend in
// the month its ledger places it.
//
// READING EVERYONE'S MONEY IS NOT READING EVERYONE'S WORK. The operator's rows
// name the project, the chat and the job, as they always have. A member named
// an administrator reads every person's rows and amounts too, but a row about
// someone else's work names only what that administrator could open anyway: a
// project they can see, a chat in it they may view. A private project or chat
// of another person stays a person, a kind and an amount, so being named an
// administrator tells nobody that it exists (my-space.md says the same of the
// projects and canvases themselves).
func (h *Handler) orgSpendLedger(w http.ResponseWriter, r *http.Request) {
	if !h.requireVerb(w, h.spacesServed()) {
		return
	}
	start := time.Date(h.clock().UTC().Year(), h.clock().UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	if month := r.URL.Query().Get("month"); month != "" {
		at, err := time.Parse("2006-01", month)
		if err != nil {
			h.fail(w, http.StatusUnprocessableEntity, "month must be YYYY-MM")
			return
		}
		start = at.UTC()
	}
	end := start.AddDate(0, 1, 0)
	everyone := h.readsOrgSpend(r)
	who, callerErr := h.callerHandle(r)
	me := factory.NormalizeHandle(who)
	if callerErr != nil {
		me = ""
	}
	if !everyone && me == "" {
		h.fail(w, http.StatusForbidden, "sign in to read your spending")
		return
	}
	mine := func(person string) bool { return everyone || person == me }
	all, err := h.config.Store.Workstreams()
	if h.failed(w, err) {
		return
	}
	// seesProject and seesChat decide what a row says besides its person and
	// amount. The operator and the person whose row it is are told all of it.
	operator := h.isOperator(r)
	v, err := h.wsViewer(r)
	if !operator && h.failed(w, err) {
		return
	}
	seen, chatsSeen := map[string]bool{}, map[string]map[string]bool{}
	seesProject := func(ws factory.OrgWorkstream, person string) bool {
		if operator || person == me && me != "" {
			return true
		}
		ok, asked := seen[ws.ID]
		if !asked {
			ok = v.canSee(ws)
			seen[ws.ID] = ok
		}
		return ok
	}
	seesChat := func(ws factory.OrgWorkstream, person, chat string) bool {
		if operator || person == me && me != "" || chat == "" {
			return true
		}
		if chatsSeen[ws.ID] == nil {
			chatsSeen[ws.ID] = h.chatsMaySee(ws, v)
		}
		return chatsSeen[ws.ID][chat]
	}
	receipts, err := h.config.Store.SpendRows(start.Format("2006-01"), end.Format("2006-01"))
	if h.failed(w, err) {
		return
	}
	saved, err := h.config.Store.ListSaved()
	if h.failed(w, err) {
		return
	}
	projectOf := map[int]string{}
	for _, ws := range all {
		if !ws.Space {
			for _, job := range ws.Jobs {
				projectOf[job] = ws.ID
			}
		}
	}
	titles := h.visibleJobTitles(r)
	rows := []api.OrgSpendRow{}
	for _, s := range receipts {
		person := factory.NormalizeHandle(s.By)
		if !mine(person) {
			continue
		}
		row := api.OrgSpendRow{At: s.At, Person: person, Kind: api.OrgSpendKindChat, USD: s.USD}
		if strings.HasPrefix(s.Key, store.AgentReceiptKey) {
			row.Kind = api.OrgSpendKindAgent
		}
		// A person's space is theirs: its rows say neither the space, the chat nor the job.
		if ws, ok := all[s.WS]; ok && !ws.Space && seesProject(ws, person) {
			row.Project, row.Job = ws.ID, s.Job
			if seesChat(ws, person, s.Chat) {
				row.Chat = s.Chat
			}
		}
		rows = append(rows, row)
	}
	for _, it := range saved {
		usd, in := factory.SpentIn(it, start, end)
		person := jobPerson(it)
		if !in || !mine(person) {
			continue
		}
		row := api.OrgSpendRow{At: factory.SpentAt(it).UTC().Format(time.RFC3339Nano), Person: person, Kind: api.OrgSpendKindJob,
			USD: usd, Job: it.ID, Title: titles[it.ID]}
		// The job's number is the Factory meter's to every administrator; the
		// project it was started from is named only to who can see it.
		if ws, ok := all[projectOf[it.ID]]; ok && seesProject(ws, person) {
			row.Project = ws.ID
		}
		rows = append(rows, row)
	}
	out := api.OrgSpendLedger{Month: start.Format("2006-01"), Everyone: everyone, People: []api.OrgSpendPerson{}, Jobs: []api.OrgSpendJob{}}
	people, jobs := map[string]float64{}, map[int]*api.OrgSpendJob{}
	for _, row := range rows {
		out.SpentUSD += row.USD
		if row.Person != "" {
			people[row.Person] += row.USD
		}
		if row.Job > 0 {
			job := jobs[row.Job]
			if job == nil {
				job = &api.OrgSpendJob{Job: row.Job, Title: titles[row.Job]}
				jobs[row.Job] = job
			}
			// The job's own spend says whose start it ran on; a chat about it does not.
			if row.Kind == api.OrgSpendKindJob {
				job.Person = row.Person
			}
			job.USD += row.USD
		}
	}
	out.SpentUSD = roundCents(out.SpentUSD)
	nameOf := h.personNames()
	for person, usd := range people {
		p := api.OrgSpendPerson{Person: person, USD: roundCents(usd)}
		if name := nameOf(person); name != person {
			p.Name = name
		}
		out.People = append(out.People, p)
	}
	slices.SortFunc(out.People, func(a, b api.OrgSpendPerson) int { return mostFirst(a.USD, b.USD, a.Person, b.Person) })
	for _, job := range jobs {
		job.USD = roundCents(job.USD)
		out.Jobs = append(out.Jobs, *job)
	}
	slices.SortFunc(out.Jobs, func(a, b api.OrgSpendJob) int {
		if a.USD == b.USD {
			return a.Job - b.Job
		}
		return mostFirst(a.USD, b.USD, "", "")
	})
	slices.SortStableFunc(rows, func(a, b api.OrgSpendRow) int { return strings.Compare(b.At, a.At) })
	if len(rows) > api.OrgSpendRowsMost {
		out.More = len(rows) - api.OrgSpendRowsMost
		rows = rows[:api.OrgSpendRowsMost]
	}
	out.Rows = rows
	h.write(w, http.StatusOK, out)
}

func mostFirst(a, b float64, ka, kb string) int {
	switch {
	case a > b:
		return -1
	case a < b:
		return 1
	}
	return strings.Compare(ka, kb)
}

// jobPerson is whose word a job's spend was made on: its latest start's
// person, else who started, took or was assigned it. Author is never it.
func jobPerson(it factory.Item) string {
	if it.StartedBy != nil && it.StartedBy.By != "" {
		return factory.NormalizeHandle(it.StartedBy.By)
	}
	for _, who := range []string{it.Starter, it.Taker, it.Assignee} {
		if who != "" {
			return factory.NormalizeHandle(who)
		}
	}
	return ""
}

// visibleJobTitles are the titles of the jobs the caller may read, by id.
func (h *Handler) visibleJobTitles(r *http.Request) map[int]string {
	titles := map[int]string{}
	if h.seam.Load == nil {
		return titles
	}
	snap, err := h.seam.Load()
	if err != nil {
		return titles
	}
	snap, _, _ = h.forViewer(r, snap)
	for _, it := range snap.Items {
		titles[it.ID] = it.Title
	}
	return titles
}

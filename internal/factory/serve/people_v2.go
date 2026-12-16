package serve

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
	"github.com/Agent-Field/codeaf/internal/searchtext"
)

const teamHandleRefusal = "this GitHub handle is not on the factory team"

// mode follows the actual serving door unless the host explicitly selects a mode.
func (h *Handler) mode() string {
	if h.config.Mode == api.FactorySolo || h.config.Mode == api.FactoryTeam {
		return h.config.Mode
	}
	if h.config.ServedBy == "tui" || h.config.ServedBy == "app" {
		return api.FactorySolo
	}
	if h.config.AccessToken != "" || h.config.TokensPath != "" || h.config.GitHubClientID != "" || h.config.ServedBy == "factory" {
		return api.FactoryTeam
	}
	return api.FactorySolo
}

func (h *Handler) operatorLogin(r *http.Request) string {
	if h.mode() == api.FactoryTeam {
		claim, err := tokens.LoadOperator(h.config.TokensPath)
		if err != nil {
			return ""
		}
		return claim.Login
	}
	if handle := factory.NormalizeHandle(h.config.OperatorLogin); handle != "" {
		return handle
	}
	handle, _ := h.seam.PersonHandle(r.Context())
	return factory.NormalizeHandle(handle)
}

// isOperator accepts script credentials or the persisted operator's signed-in identity.
func (h *Handler) isOperator(r *http.Request) bool {
	if call, ok := agentCallOf(r); ok {
		return call.operator
	}
	if h.floorToken(bearer(r)) {
		return true
	}
	if session, ok := h.credential(r); ok {
		return session.profile != nil && session.profile.Handle != "" && session.profile.Handle == h.operatorLogin(r)
	}
	_, cookieErr := r.Cookie(accessCookieName)
	return bearer(r) == "" && cookieErr != nil && h.loopbackOwner(r)
}

func (h *Handler) requireOperator(w http.ResponseWriter, r *http.Request) bool {
	if h.isOperator(r) {
		return true
	}
	h.fail(w, http.StatusForbidden, "only the operator can do this")
	return false
}

func (h *Handler) operatorEvent(r *http.Request, kind, object, detail string) error {
	if h.config.Record == nil {
		return nil
	}
	handle := h.operatorLogin(r)
	name := ""
	if handle != "" {
		name = "@" + handle
	}
	_, err := h.config.Record.Append(r.Context(), record.Event{Kind: kind, Handle: handle, Object: object,
		Actor: record.Actor{Kind: "person", Name: name, Operator: true}, Detail: strings.TrimSpace(detail + " as operator")})
	return err
}

func personStatus(last time.Time, now time.Time) string {
	if last.IsZero() {
		return api.PersonInvited
	}
	if !now.Before(last.Add(api.PersonIdleAfter)) {
		return api.PersonAway
	}
	return api.PersonActive
}

func (h *Handler) peopleDirectory(w http.ResponseWriter, r *http.Request) {
	passive := passiveReadOf(r) != nil
	out := api.People{Factory: h.factory, Mode: h.mode(), People: []api.Person{}}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	if len(query) > 256 {
		h.fail(w, http.StatusUnprocessableEntity, "person search is limited to 256 bytes")
		return
	}
	matches := func(handle, name string) bool {
		return strings.Contains(strings.ToLower(handle), query) || strings.Contains(strings.ToLower(name), query)
	}
	if out.Mode == api.FactorySolo {
		h.write(w, http.StatusOK, out)
		return
	}
	caller, _ := h.callerHandle(r)
	var excludedMembers map[string]bool
	if id := r.URL.Query().Get("exclude_team"); passive && id != "" {
		if !h.requireVerb(w, h.config.Store != nil) {
			return
		}
		teams, err := h.config.Store.Teams()
		if h.failed(w, err) {
			return
		}
		index := slices.IndexFunc(teams, func(team store.Team) bool { return team.ID == id })
		if index == -1 {
			h.fail(w, http.StatusNotFound, "team not found")
			return
		}
		excludedMembers = make(map[string]bool, len(teams[index].Members))
		for _, member := range teams[index].Members {
			excludedMembers[factory.NormalizeHandle(member)] = true
		}
	}
	operator := h.operatorLogin(r)
	members := h.memberList()
	known := map[string]bool{}
	var roles map[string]factory.PersonRole
	profiles := map[string]factory.ProfileAppearance{}
	if h.config.Store != nil {
		roles, _ = h.config.Store.PersonRoles()
		profiles, _ = h.config.Store.ProfileAppearances()
	}
	for _, member := range members {
		known[member.Handle] = true
	}
	if !known[operator] && operator != "" {
		known[operator] = true
		members = append(members, api.Member{Handle: operator, LastSeen: h.now()})
	}
	accounts, _ := h.loadAccounts()
	var zones map[string]factory.PersonTimeZone
	if h.config.Store != nil {
		var err error
		zones, err = h.config.Store.PersonTimeZones()
		if h.failed(w, err) {
			return
		}
	}
	now := h.now()
	// AN INVITED ADDRESS IS THE OPERATOR'S TO READ. Everyone else's list is
	// exactly what it was.
	emails := map[string]string{}
	if caller != "" && caller == operator {
		for _, row := range h.tokenRows() {
			if row.Invite == nil || row.Revoked || row.Invite.Settled.IsZero() || row.Invite.Email == "" {
				continue
			}
			emails[factory.NormalizeHandle(row.Invite.Handle)] = row.Invite.Email
		}
	}
	var recipient, handle string
	if passive {
		handle = factory.NormalizeHandle(r.URL.Query().Get("handle"))
		recipient = factory.NormalizeHandle(r.URL.Query().Get("recipient"))
	}
	for _, member := range members {
		if recipient != "" && factory.NormalizeHandle(member.Handle) != recipient || handle != "" && factory.NormalizeHandle(member.Handle) != handle {
			continue
		}
		if !matches(member.Handle, member.Name) {
			continue
		}
		role := memberRole(roles, member.Handle)
		if excludedMembers != nil && (member.Handle == caller || role != roleMember || excludedMembers[factory.NormalizeHandle(member.Handle)]) {
			continue
		}
		if _, ok := accounts.Find(member.Handle); ok {
			member.Kind = signInPassword
		} else if member.Kind == "" {
			member.Kind = signInGitHub
		}
		p := api.Person{Factory: h.factory, Handle: member.Handle, Login: member.Handle, Kind: member.Kind, Role: role, You: member.Handle == caller,
			Operator: member.Handle == operator, Status: personStatus(member.LastSeen, h.now()), Owns: []api.Ownership{}, Machines: []api.Machine{}}
		p.Name, p.AvatarURL = member.Name, member.AvatarURL
		p.ProfileAppearance = profiles[factory.NormalizeHandle(member.Handle)]
		h.addPersonLocalTime(&p, zones[member.Handle].TimeZone, now)
		last := member.LastSeen
		if !last.IsZero() {
			p.LastSeen = &last
		}
		if joined := member.JoinedAt; !joined.IsZero() {
			p.JoinedAt = &joined
		}
		p.Email = emails[factory.NormalizeHandle(member.Handle)]
		if passive {
			out.People = append(out.People, p)
			continue
		}
		var err error
		p.Runners, err = h.runnerList(r, member.Handle)
		if h.failed(w, err) {
			return
		}
		if h.isOperator(r) || p.You {
			p.Sessions = h.sessionsFor(member.Handle)
		}
		if h.seam.Load != nil {
			snap, err := h.seam.Load()
			if h.failed(w, err) {
				return
			}
			snap, _, _ = h.forViewer(r, snap)
			for _, it := range snap.Items {
				if it.Person() != member.Handle || it.State == factory.StateShipped || it.State == factory.StateDismissed {
					continue
				}
				p.AssignedNow++
				if factory.NeedsKind(it) != "" || it.QKind == "runner_offline" {
					p.WaitingOn++
				}
			}
		}
		out.People = append(out.People, p)
	}
	// Invited links without a bound profile name people before their first sign-in.
	for _, tok := range h.tokenRows() {
		if excludedMembers != nil || recipient != "" || handle != "" && factory.NormalizeHandle(tok.InvitedLogin) != handle || tok.Revoked || tok.Profile != nil || tok.InvitedLogin == "" || (!tok.Expires.IsZero() && !h.now().Before(tok.Expires)) || known[tok.InvitedLogin] {
			continue
		}
		if !matches(tok.InvitedLogin, tok.InvitedName) {
			continue
		}
		known[tok.InvitedLogin] = true
		p := api.Person{Factory: h.factory, Handle: tok.InvitedLogin, Login: tok.InvitedLogin, Status: api.PersonInvited, Runners: []api.Runner{}, Owns: []api.Ownership{}, Machines: []api.Machine{}}
		p.Name = tok.InvitedName
		out.People = append(out.People, p)
	}
	if passive {
		if query != "" {
			rank := func(p api.Person) int {
				if strings.EqualFold(p.Handle, query) {
					return -1
				}
				return min(searchtext.Relevance(p.Handle, query), searchtext.Relevance(p.Name, query))
			}
			slices.SortStableFunc(out.People, func(a, b api.Person) int { return rank(a) - rank(b) })
		}
		out.People, out.Truncated = searchRefRows(out.People, 100, searchRefBudget)
	}
	h.write(w, http.StatusOK, out)
}

func (h *Handler) sessionsFor(handle string) []api.Session {
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	out := []api.Session{}
	for _, s := range h.sessions.ids {
		if profileHandle(s) == handle && h.sessionUsable(s) {
			out = append(out, api.Session{ID: s.id, Device: s.device, OS: deviceOS(s.device), Created: s.created, LastSeen: s.lastSeen})
		}
	}
	return out
}

func (h *Handler) operatorRevokePerson(w http.ResponseWriter, r *http.Request) {
	if !h.requireOperator(w, r) {
		return
	}
	handle := factory.NormalizeHandle(r.PathValue("handle"))
	if !personHandle.MatchString(handle) {
		h.fail(w, http.StatusUnprocessableEntity, "person handle must be a GitHub handle")
		return
	}
	// The organization is claimed in the owner's name: without their account
	// no one reaches an owner-only route, so they are removed only by the host.
	if handle == factory.NormalizeHandle(h.operatorLogin(r)) {
		h.fail(w, http.StatusUnprocessableEntity, "the organization's owner cannot be removed")
		return
	}
	heir, ok := h.workstreamHeir(w, r, handle)
	if !ok {
		return
	}
	if h.failed(w, h.revokePerson(handle, true)) {
		return
	}
	// Their hosted chats hold a model bearer of their own, which sign-in revocation does not reach.
	h.endHostedLifeOf(r.Context(), handle)
	// A removed password person's password signs nobody in any more.
	err := tokens.RemoveAccount(h.config.TokensPath, handle)
	h.forgetAccounts()
	if h.failed(w, err) {
		return
	}
	// The invite they joined by is closed too, so People stops listing them as Joined (v2 J4): a removed person is
	// gone from the table, and inviting the same email again makes a fresh invite.
	if h.failed(w, closeInvitesOf(h.config.TokensPath, handle, h.now())) {
		return
	}
	// WHAT OTHERS GAVE THEM GOES TOO, whichever door they came in by: a grant left on someone's chat would apply again
	// to anyone who later joins under the same handle (found on a production run, 2026-11-25).
	ended, err := h.endGrantsOf(handle)
	if h.failed(w, err) {
		return
	}
	// A person the operator removes leaves every team with their sign-ins,
	// and their workstreams go to an heir rather than keep a gone owner.
	if h.failed(w, h.leaveEveryTeam(r, handle)) {
		return
	}
	given, err := h.handOnWorkstreams(handle, heir, h.orgActor(r))
	if h.failed(w, err) {
		return
	}
	// THE TASKS THEY OWN ARE OFFERED TO WHOEVER REMOVED THEM (v2 J4, C6), so
	// nothing is left without an owner: they arrive in that person's "Handed
	// to you", from the person who left, to hand on.
	if admin := h.orgActor(r); h.config.Store != nil && admin != "" && admin != handle {
		from := &factory.PersonRef{ID: handle, Name: h.personNames()(handle)}
		if h.failed(w, h.rebindTasks(r, handle, admin, admin, from)) {
			return
		}
	}
	detail := "jobs moved to Unassigned"
	if given > 0 {
		detail += fmt.Sprintf("; %d workstreams given to @%s", given, heir)
	}
	if ended > 0 {
		detail += fmt.Sprintf("; %d grants ended", ended)
	}
	h.finish(w, h.operatorEvent(r, record.SessionsRevoked, "person:"+handle, detail))
}

// endGrantsOf deletes every grant that names a removed person and answers how many it deleted.
func (h *Handler) endGrantsOf(handle string) (int, error) {
	if h.config.Store == nil {
		return 0, nil
	}
	return h.config.Store.RemoveGrantsOfSubject("person", factory.NormalizeHandle(handle))
}

// revokePerson ends sign-ins and runner credentials. Leaving the
// organization also ends the person's bot credentials.
func (h *Handler) revokePerson(handle string, leaving bool) error {
	if leaving {
		h.botCreateMu.Lock()
		defer h.botCreateMu.Unlock()
	}
	h.sessions.mu.Lock()
	for key, s := range h.sessions.ids {
		if profileHandle(s) == handle {
			delete(h.sessions.ids, key)
		}
	}
	h.releaseToken(handle)
	err := h.saveSessions()
	h.sessions.mu.Unlock()
	if err != nil {
		return err
	}
	h.closePersonDocs(handle)
	if leaving && h.config.Store != nil {
		if err := h.config.Store.ClearPersonRole(handle); err != nil {
			return err
		}
		if err := h.config.Store.DisableBotsOf(handle, store.ErrBotDisabled.Error(), h.now()); err != nil {
			return err
		}
	}
	if h.workers != nil {
		h.workers.mu.Lock()
		for key, row := range h.workers.credentials {
			if row.Worker.Handle == handle {
				delete(h.workers.credentials, key)
			}
		}
		err = h.workers.saveRegistry()
		h.workers.mu.Unlock()
		if err != nil {
			return err
		}
		if h.workers.desk != nil {
			if err := h.workers.desk.UnassignPerson(handle); err != nil {
				return err
			}
		}
	}
	if h.viewer != nil {
		h.viewer.mu.Lock()
		delete(h.viewer.people, handle)
		delete(h.viewer.github, handle)
		h.viewer.mu.Unlock()
	}
	return nil
}

// soloJob removes the team assignment field from a solo response.
func (h *Handler) soloJob(job *api.Job, stored factory.Item, caller string) {
	it := api.ToItem(*job)
	decisionPaused := factory.RecoveryPaused(stored)
	canPauseDecision := h.recoveryPauseAvailable() && !decisionPaused && factory.CanPauseDecision(stored)
	if canPauseDecision || decisionPaused {
		it = stored
	}
	it.Assignee, it.Taker, it.Starter, it.SourceAssignees = "", "", "", nil
	job.Can = api.CanFor(it, caller, h.clock())
	job.Can.Hold = job.Can.Hold || canPauseDecision
	// Solo has one caller and no assignment field; its signed-in person still
	// decides every waiting approval. Team approval keeps its owner checks.
	if a := factory.JobApproval(it); !decisionPaused && a != nil && a.State == "waiting" {
		job.Can.Approve = factory.NormalizeHandle(caller) != ""
	}
	h.folderCan(job, stored)
	job.AssignedTo = ""
	job.Assignee, job.WaitingFor = "", ""
	job.Can.AssignToMe = false
	// Solo's one caller answers every plan, so only the run decides. It is read
	// off the stored item: the wire's steps do not carry the finished result
	// that the shape older workers stored is recognised by.
	if !decisionPaused {
		_, job.Can.RejectPlan = factory.PlanSendsBack(stored)
		job.Can.RejectPlan = job.Can.RejectPlan || factory.AgentFieldPause(stored)
		job.Can.SpendAnswer = stored.State == factory.StateNeedsYou && stored.QKind == factory.QKindSpendStopped
	}
	if job.Desk != nil {
		job.Desk.Assignee, job.Desk.Starter, job.Desk.Taker, job.Desk.Assignees = "", "", "", nil
	}
}

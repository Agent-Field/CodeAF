package serve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/record"
	"github.com/Agent-Field/codeaf/internal/guard"
)

// repoVisibilityTTL is how long one GitHub answer is reused. A queue paint
// must not ask once per repository, and a revoked token is noticed on the
// next miss rather than held for the life of the process.
const repoVisibilityTTL = 10 * time.Minute

// viewerState remembers who has signed in and which repositories their
// GitHub token can read. Durable sessions restore this cache at startup.
// LOCK ORDER: accessSessions.mu before viewerState.mu, never the reverse.
type viewerState struct {
	mu     sync.Mutex
	people map[string]memberMemory
	grants map[string]repoGrant
	github map[string]string
	// limits holds GitHub's spent rate limit per token hash. It is kept apart
	// from grants: a limit says nothing about any one repository.
	limits map[string]repoLimit
}

type memberMemory struct {
	profile  api.Profile
	joined   time.Time
	lastSeen time.Time
}

type repoGrant struct {
	allow bool
	until time.Time
}

// repoLimit is GitHub's own retry time for a token, used until the earlier of
// that time and one visibility TTL, so a far-off retry time is checked again.
type repoLimit struct {
	retry time.Time
	until time.Time
}

func newViewerState() *viewerState {
	return &viewerState{
		people: map[string]memberMemory{},
		grants: map[string]repoGrant{},
		github: map[string]string{},
		limits: map[string]repoLimit{},
	}
}

// see records a signed-in person. An empty token does not forget one already
// held, and a later sign-in does not move joined earlier than the first.
func (v *viewerState) see(profile api.Profile, joined, seen time.Time, token string) {
	if v == nil || profile.Handle == "" {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	known := v.people[profile.Handle]
	if known.profile.Handle == "" {
		known.profile = profile
		known.joined = joined
	} else {
		if profile.Name != "" {
			known.profile.Name = profile.Name
		}
		if profile.AvatarURL != "" {
			known.profile.AvatarURL = profile.AvatarURL
		}
		if len(profile.Scopes) > 0 {
			known.profile.Scopes = profile.Scopes
		}
		if !joined.IsZero() && (known.joined.IsZero() || joined.Before(known.joined)) {
			known.joined = joined
		}
	}
	if seen.After(known.lastSeen) {
		known.lastSeen = seen
	}
	v.people[profile.Handle] = known
	if token != "" {
		v.github[profile.Handle] = token
	}
}

func (v *viewerState) token(handle string) string {
	if v == nil {
		return ""
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.github[handle]
}

// releaseToken drops the GitHub token once no live session of this handle
// remains. The caller holds accessSessions.mu.
func (h *Handler) releaseToken(handle string) {
	if handle == "" || h.viewer == nil {
		return
	}
	for _, session := range h.sessions.ids {
		if session.profile != nil && session.profile.Handle == handle && session.githubToken != "" && h.sessionUsable(session) {
			h.viewer.see(*session.profile, session.created, session.lastSeen, session.githubToken)
			return
		}
	}
	h.viewer.mu.Lock()
	delete(h.viewer.github, handle)
	h.viewer.mu.Unlock()
}

// itemRepo is the GitHub owner/name a job belongs to ([factory.RepoOf]), in
// lower case for the visibility keys. A short name joins the product; anything
// that is not owner/name is not a repository we can check.
func itemRepo(it factory.Item) string { return strings.ToLower(factory.RepoOf(it)) }

func repoKeys(s factory.Snapshot) []string {
	keys := make([]string, 0, len(s.Items)+len(s.Repos))
	for _, it := range s.Items {
		keys = append(keys, itemRepo(it))
	}
	for _, repo := range s.Repos {
		keys = append(keys, repo.Name)
	}
	for _, src := range s.Sources {
		keys = append(keys, src.Repos...)
	}
	for name := range s.Checkouts {
		keys = append(keys, name)
	}
	return keys
}

// repoAccess is the set of owner/name keys this caller may read. filter is
// false for the owner: loopback without a GitHub profile, and the host token.
// A signed-in profile reads what its own GitHub token can read AND the
// organization's repositories (org_repos.go); with no token of its own it
// reads only the organization's.
func (h *Handler) repoAccess(r *http.Request, keys []string) (map[string]bool, bool) {
	sight, filter := h.repoSight(r, keys)
	return sight.allow, filter
}

// repoAccessDecided is [Handler.repoAccess] that also names the keys GitHub
// gave no answer for just now (a 5xx, a failed connection, a spent rate
// limit or an ended sign-in): those read as not allowed, and are not known
// to be.
func (h *Handler) repoAccessDecided(r *http.Request, keys []string) (allow, unknown map[string]bool, filter bool) {
	sight, filter := h.repoSight(r, keys)
	return sight.allow, sight.unknown, filter
}

// repoSightOf is what repoSight answers: allow is every key the caller may
// read, viaOrg the keys it may read ONLY because the organization turned them
// on, which its own GitHub token does not reach, and unknown the keys GitHub
// gave no answer for just now (they read as not allowed, and are not known
// to be).
type repoSightOf struct {
	allow   map[string]bool
	viaOrg  map[string]bool
	unknown map[string]bool
}

// repoSight is repoAccess with the reason for each key kept apart, for the
// doors that ask more of a repository reached through the organization alone
// (a new job on one is made in a workstream the caller can edit).
func (h *Handler) repoSight(r *http.Request, keys []string) (repoSightOf, bool) {
	return h.repoSightBatched(r, keys, 1)
}

// Only repository inventory and picker reads fan out. Keep the normal single-key checks and
// the other readers' ordering, including their handling of partial visibility.
const inventoryBatch = 8

func (h *Handler) repoSightBatched(r *http.Request, keys []string, batch int) (repoSightOf, bool) {
	if call, _ := agentCallOf(r); call.bot != "" {
		// Workstream tasks can include jobs. A bot can see the organization's
		// repositories there without using any person's GitHub credential.
		org := h.orgRepos(r, call.handle)
		return repoSightOf{allow: org, viaOrg: org}, true
	}
	var session accessSession
	var ok bool
	trial, isTrial := r.Context().Value(trialSessionKey{}).(*accessSession)
	if isTrial {
		session, ok = *trial, true
	} else if call, agent := agentCallOf(r); agent && h.mode() != api.FactorySolo {
		session, ok = accessSession{profile: &api.Profile{Handle: call.handle}}, true
	} else {
		session, ok = h.credential(r)
	}
	if !ok {
		// An ended sign-in never falls back to the owner's unfiltered view,
		// including when a long-lived event stream outlasts its credential.
		if state, ok := r.Context().Value(authErrorKey{}).(*authErrorState); ok && state.err != nil {
			return repoSightOf{allow: map[string]bool{}, viaOrg: map[string]bool{}}, true
		}
		return repoSightOf{}, false
	}
	if session.profile == nil || session.profile.Handle == "" {
		return repoSightOf{}, false
	}
	token := session.githubToken
	if token == "" && h.viewer != nil {
		token = h.viewer.token(session.profile.Handle)
	}
	// A link's sign-in is still judged by what the person's OWN token reads
	// (device.go): the organization's repositories are what a member reads
	// once in, never a reason to let a GitHub stranger in.
	org := map[string]bool{}
	if !isTrial {
		org = h.orgRepos(r, session.profile.Handle)
	}
	sight := repoSightOf{allow: map[string]bool{}, viaOrg: map[string]bool{}}
	record := func(key string, own, known bool) {
		sight.allow[key] = own || org[key]
		if !own && org[key] {
			sight.viaOrg[key] = true
		}
		if !known && !org[key] {
			if sight.unknown == nil {
				sight.unknown = map[string]bool{}
			}
			sight.unknown[key] = true
		}
	}
	seen := map[string]bool{}
	var pending []string
	for _, key := range keys {
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" || strings.Count(key, "/") != 1 || seen[key] {
			continue
		}
		seen[key] = true
		if token != "" && batch > 1 {
			pending = append(pending, key)
			continue
		}
		own, known := false, true
		if token != "" {
			own, known = h.repoAllowed(r, token, key)
		}
		record(key, own, known)
		if state, ok := r.Context().Value(authErrorKey{}).(*authErrorState); ok && state.err != nil {
			break
		}
	}
	// Only inventory reads batch the viewer's GitHub checks. Other readers,
	// including event replay, keep the synchronous cached path above.
	for group := range slices.Chunk(pending, batch) {
		if r.Context().Err() != nil {
			break
		}
		// A check can expire a sign-in or record a rate limit. Keep mutable
		// error state private, then merge on the request goroutine.
		type decision struct {
			own, known bool
			auth       authErrorState
		}
		decisions := make([]decision, len(group))
		var wg sync.WaitGroup
		for i, key := range group {
			d := &decisions[i]
			wg.Add(1)
			guard.Go("factory/repository visibility", func() {
				defer wg.Done()
				req := r.WithContext(context.WithValue(r.Context(), authErrorKey{}, &d.auth))
				d.own, d.known = h.repoAllowed(req, token, key)
			})
		}
		wg.Wait()
		for i, key := range group {
			d := decisions[i]
			if d.auth.err != nil {
				h.setAuthError(r, d.auth.err)
				return sight, true
			}
			if !d.auth.githubRetryAt.IsZero() {
				h.githubLimitMet(r, d.auth.githubRetryAt)
			}
			record(key, d.own, d.known)
		}
	}
	return sight, true
}

// jobReadable is whether the caller may read this one job: its repository
// is visible to them, or it has none and [Handler.repolessReader] lets them,
// and [Handler.jobVisible] agrees.
func (h *Handler) jobReadable(r *http.Request, it factory.Item) bool {
	return (h.repoVisible(r, itemRepo(it)) || h.repolessReader(r)(it)) && h.jobVisible(r, it)
}

// repolessReader answers which jobs with no repository yet (a Slack message
// no rule has routed) the caller may read. NO REPOSITORY IS NOT EVERYONE'S:
// such a job is read by the organization's owner and administrators, and by
// the person who started it, named by their confirmed link to the account
// that sent it ([factory.Item.AuthorAccount]); every other member is told it
// does not exist. A job with a repository answers false here: its repository
// decides.
func (h *Handler) repolessReader(r *http.Request) func(factory.Item) bool {
	var (
		once   sync.Once
		admin  bool
		me     string
		linked map[string]string
	)
	resolve := func() {
		if h.isOperator(r) {
			admin = true
			return
		}
		handle, err := h.callerHandle(r)
		if err != nil || handle == "" {
			return
		}
		me = factory.NormalizeHandle(handle)
		if admin = h.isStoredAdmin(me); admin || h.config.Store == nil {
			return
		}
		linked, _ = h.config.Store.IdentityLinkedAccounts()
	}
	return func(it factory.Item) bool {
		if itemRepo(it) != "" {
			return false
		}
		once.Do(resolve)
		if admin {
			return true
		}
		return me != "" && it.AuthorAccount != "" && factory.NormalizeHandle(linked[it.AuthorAccount]) == me
	}
}

func (h *Handler) repoVisible(r *http.Request, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	batch, _ := r.Context().Value(jobSightKey{}).(*jobSightBatch)
	if batch != nil {
		auth, _ := r.Context().Value(authErrorKey{}).(*authErrorState)
		if visible, known := batch.repos[name]; known && (auth == nil || auth.err == nil) {
			return visible
		}
	}
	allow, filter := h.repoAccess(r, []string{name})
	visible := !filter || name != "" && allow[name]
	if batch != nil {
		batch.repos[name] = visible
	}
	return visible
}

// repoAllowed is GitHub's answer for this token and key, kept for a while.
// known is false when GitHub gave no answer just now; allow is then false.
func (h *Handler) repoAllowed(r *http.Request, token, key string) (allow, known bool) {
	sum := sha256.Sum256([]byte(token))
	who := hex.EncodeToString(sum[:])
	cacheKey := who + "\n" + key
	now := h.now()
	if h.viewer != nil {
		h.viewer.mu.Lock()
		grant, ok := h.viewer.grants[cacheKey]
		limit := h.viewer.limits[who]
		h.viewer.mu.Unlock()
		if ok && now.Before(grant.until) {
			return grant.allow, true
		}
		// GitHub said this token's limit is spent: until its retry time every
		// uncached repository answers that, without asking GitHub again. A
		// limit says nothing about the repository, so it is not known.
		if now.Before(limit.until) {
			h.githubLimitMet(r, limit.retry)
			return false, false
		}
	}
	if p := passiveReadOf(r); p != nil && !p.asksGitHub {
		return false, false
	}
	allow, cache, retry := h.askRepo(r, token, key)
	switch {
	case !retry.IsZero():
		h.githubLimitMet(r, retry)
		h.viewer.limit(who, retry, h.now())
	case cache && h.viewer != nil:
		h.viewer.mu.Lock()
		h.viewer.grants[cacheKey] = repoGrant{allow: allow, until: h.now().Add(repoVisibilityTTL)}
		h.viewer.mu.Unlock()
	}
	return allow, cache
}

// limit keeps GitHub's retry time for a token for at most one visibility TTL,
// and drops limits that have ended.
func (v *viewerState) limit(who string, retry, now time.Time) {
	if v == nil {
		return
	}
	until := now.Add(repoVisibilityTTL)
	if retry.Before(until) {
		until = retry
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for hash, old := range v.limits {
		if !now.Before(old.until) {
			delete(v.limits, hash)
		}
	}
	v.limits[who] = repoLimit{retry: retry, until: until}
}

// githubLimitMet tells this request's repository route to answer retry_at.
func (h *Handler) githubLimitMet(r *http.Request, retry time.Time) {
	if state, ok := r.Context().Value(authErrorKey{}).(*authErrorState); ok {
		state.githubRetryAt = retry
	}
}

// askRepo is GitHub's own answer for this token. A 5xx or transport failure
// is not cached: the next read tries again. A spent limit returns GitHub's
// retry time instead of an answer. 200 is readable; anything else definitive
// is not.
func (h *Handler) askRepo(r *http.Request, token, key string) (allow, cache bool, retry time.Time) {
	owner, name, ok := strings.Cut(key, "/")
	if !ok || owner == "" || name == "" {
		return false, true, time.Time{}
	}
	endpoint := "https://api.github.com/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
	status, header, err := h.githubVisibilityStatus(r, endpoint, token)
	if status == http.StatusUnauthorized {
		h.endGitHub(r, token)
		return false, false, time.Time{}
	}
	if err != nil || status >= 500 {
		return false, false, time.Time{}
	}
	if githubLimitSpent(status, header) {
		return false, false, h.repoIssuesRetryAt(header)
	}
	return status == http.StatusOK, true, time.Time{}
}

// forViewer narrows a floor to the repositories this caller can read.
// The owner gets the snapshot unchanged. A viewer who can see every
// repository also does, so factory-wide totals stay intact. A partial
// viewer gets recomputed job totals, and since-counters cleared, because
// those counters are not stored per repository. The bool is true when
// the returned snapshot is still the whole floor.
//
// A job its workstream hides from the caller is then taken out the same way,
// with the totals recomputed over what is left (job_access.go).
func (h *Handler) forViewer(r *http.Request, s factory.Snapshot) (factory.Snapshot, string, bool) {
	out, reason, whole := h.forViewerRepos(r, s)
	if !h.workstreamsMatter() || len(out.Items) == 0 {
		return out, reason, whole
	}
	sight := h.jobSight(r)
	keep := make(map[int]bool, len(out.Items))
	for _, it := range out.Items {
		if sight(it) {
			keep[it.ID] = true
		}
	}
	if len(keep) == len(out.Items) {
		return out, reason, whole
	}
	return keepJobs(out, keep), reason, false
}

// keepJobs is s with only the jobs keep names, and every job total recomputed
// over those, the item half of narrowView.
func keepJobs(s factory.Snapshot, keep map[int]bool) factory.Snapshot {
	out := s
	items := make([]factory.Item, 0, len(keep))
	for _, it := range s.Items {
		if keep[it.ID] {
			items = append(items, it)
		}
	}
	out.Items = items
	out.Daily = factory.DailySpent(items, s.Now)
	out.Shift = factory.Shift{Since: s.Shift.Since}
	today, week := factory.MergedCounts(items, s.Now)
	out.Shift.MergedToday, out.Shift.MergedWeek = today, week
	out.BusyAll = ""
	out.LastReadCost = 0
	if s.Busy != nil {
		next := map[int]string{}
		for id, word := range s.Busy {
			if keep[id] {
				next[id] = word
			}
		}
		out.Busy = next
	}
	marked := make([]int, 0, len(s.Marked))
	for _, id := range s.Marked {
		if keep[id] {
			marked = append(marked, id)
		}
	}
	out.Marked = marked
	return out
}

func (h *Handler) forViewerRepos(r *http.Request, s factory.Snapshot) (factory.Snapshot, string, bool) {
	// Watched repositories belong in the picker before their first job exists.
	// Preserve existing recipe facts and add only missing watched names, each
	// with what its own pipeline says, so a first job can state its budget.
	if h.config.Store != nil {
		if watched, err := h.config.Store.Repos(); err == nil {
			known := len(s.Repos)
			s = withWatchedRepos(s, watched, h.config.Store.CheckoutDir)
			h.readRecipes(s.Repos[known:])
		}
	}
	allow, filter := h.repoAccess(r, repoKeys(s))
	if !filter {
		return s, "", true
	}
	// Jobs with no repository pass on the caller's own sight of each
	// ([Handler.repolessReader]), not on a repository's.
	reads := h.repolessReader(r)
	if !anyAllowed(allow) && !slices.ContainsFunc(s.Items, reads) {
		return emptyView(s), api.ReasonNoVisibleRepos, false
	}
	if coversFloor(s, allow, reads) {
		return s, "", true
	}
	return narrowView(s, allow, reads), "", false
}

// withWatchedRepos adds each watched repository the floor has no job in yet,
// with the folder the store records for it: setup records a clone or a
// person's own folder before the first job exists, and that row must read
// checked out like one with jobs.
func withWatchedRepos(s factory.Snapshot, watched []string, checkout func(repo string) string) factory.Snapshot {
	seen := map[string]bool{}
	for _, repo := range s.Repos {
		seen[strings.ToLower(repo.Name)] = true
	}
	s.Repos = append([]factory.Repo(nil), s.Repos...)
	for _, name := range watched {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" && !seen[name] {
			s.Repos = append(s.Repos, factory.Repo{Name: name})
			seen[name] = true
			s.Checkouts = withCheckout(s.Checkouts, name, checkout(name))
		}
	}
	return s
}

// withCheckout is checkouts with repo's folder added, a copy so the
// snapshot's own map is never written; an empty folder adds nothing.
func withCheckout(checkouts map[string]string, repo, dir string) map[string]string {
	if dir == "" {
		return checkouts
	}
	out := make(map[string]string, len(checkouts)+1)
	for k, v := range checkouts {
		out[k] = v
	}
	out[repo] = dir
	return out
}

// readRecipes fills in each repository's recipe, the same read a repository
// with jobs gets on the floor. A read that fails leaves the repository listed
// with no recipe: a figure nobody chose is never shown.
func (h *Handler) readRecipes(repos []factory.Repo) {
	if h.seam.RecipeAt == nil {
		return
	}
	for i := range repos {
		if recipe, _, _, err := h.seam.RecipeAt(repos[i].Name); err == nil {
			repos[i].Recipe, repos[i].Habits = recipe, recipe.Habits
		}
	}
}

func anyAllowed(allow map[string]bool) bool {
	for _, ok := range allow {
		if ok {
			return true
		}
	}
	return false
}

// itemAllowed is whether one job is on the caller's floor: by its
// repository, or, with none, by repoless (nil reads none).
func itemAllowed(it factory.Item, allow map[string]bool, repoless func(factory.Item) bool) bool {
	if key := itemRepo(it); key != "" {
		return allow[key]
	}
	return repoless != nil && repoless(it)
}

func coversFloor(s factory.Snapshot, allow map[string]bool, repoless func(factory.Item) bool) bool {
	for _, it := range s.Items {
		if !itemAllowed(it, allow, repoless) {
			return false
		}
	}
	for _, repo := range s.Repos {
		if githubNameHidden(repo.Name, allow) {
			return false
		}
	}
	for _, src := range s.Sources {
		for _, name := range src.Repos {
			if githubNameHidden(name, allow) {
				return false
			}
		}
	}
	for name := range s.Checkouts {
		if githubNameHidden(name, allow) {
			return false
		}
	}
	return true
}

func githubNameHidden(name string, allow map[string]bool) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	return strings.Count(key, "/") == 1 && !allow[key]
}

func emptyView(s factory.Snapshot) factory.Snapshot {
	out := s
	out.Items = []factory.Item{}
	out.Repos = []factory.Repo{}
	out.Benches = 0
	out.Daily = 0
	out.Rail = 0
	out.Shift = factory.Shift{Since: s.Shift.Since}
	out.Busy = nil
	out.BusyAll = ""
	out.LastReadCost = 0
	out.Marked = nil
	if s.Checkouts != nil {
		out.Checkouts = map[string]string{}
	}
	out.Sources = blankSources(s.Sources)
	return out
}

func narrowView(s factory.Snapshot, allow map[string]bool, repoless func(factory.Item) bool) factory.Snapshot {
	out := s
	items := make([]factory.Item, 0, len(s.Items))
	ids := map[int]bool{}
	for _, it := range s.Items {
		if !itemAllowed(it, allow, repoless) {
			continue
		}
		items = append(items, it)
		ids[it.ID] = true
	}
	repos := make([]factory.Repo, 0, len(s.Repos))
	for _, repo := range s.Repos {
		if nameAllowed(repo.Name, allow) {
			repos = append(repos, repo)
		}
	}
	out.Items = items
	out.Repos = repos
	out.Daily = factory.DailySpent(items, s.Now)
	out.Shift = factory.Shift{Since: s.Shift.Since}
	today, week := factory.MergedCounts(items, s.Now)
	out.Shift.MergedToday, out.Shift.MergedWeek = today, week
	out.BusyAll = ""
	out.LastReadCost = 0
	if s.Busy != nil {
		next := map[int]string{}
		for id, word := range s.Busy {
			if ids[id] {
				next[id] = word
			}
		}
		out.Busy = next
	}
	marked := make([]int, 0, len(s.Marked))
	for _, id := range s.Marked {
		if ids[id] {
			marked = append(marked, id)
		}
	}
	out.Marked = marked
	if s.Checkouts != nil {
		next := map[string]string{}
		for name, dir := range s.Checkouts {
			if nameAllowed(name, allow) {
				next[name] = dir
			}
		}
		out.Checkouts = next
	}
	sources := blankSources(s.Sources)
	for i := range sources {
		sources[i].Repos = keepNames(s.Sources[i].Repos, allow)
	}
	out.Sources = sources
	return out
}

func blankSources(in []factory.SourceInfo) []factory.SourceInfo {
	out := make([]factory.SourceInfo, len(in))
	copy(out, in)
	for i := range out {
		out[i].Repos = nil
		out[i].Items = 0
		out[i].Read = 0
		out[i].Of = 0
	}
	return out
}

func nameAllowed(name string, allow map[string]bool) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if allow[name] {
		return true
	}
	if strings.Contains(name, "/") {
		return false
	}
	for key, ok := range allow {
		if !ok {
			continue
		}
		_, tail, found := strings.Cut(key, "/")
		if found && tail == name {
			return true
		}
	}
	return false
}

func keepNames(names []string, allow map[string]bool) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if allow[strings.ToLower(strings.TrimSpace(name))] {
			out = append(out, name)
		}
	}
	return out
}

// filterAudit drops events whose job is not in a repository this viewer can
// read. An event with no job stays. An event whose job is gone from the
// floor is dropped, so a hidden job cannot be inferred from the record.
func (h *Handler) filterAudit(r *http.Request, events []record.Event) []record.Event {
	if h.seam.Load == nil {
		return []record.Event{}
	}
	snap, err := h.seam.Load()
	if err != nil {
		return []record.Event{}
	}
	byID := map[int]string{}
	keys := make([]string, 0, len(snap.Items))
	sight := h.jobSight(r)
	hidden := map[int]bool{}
	for _, it := range snap.Items {
		key := itemRepo(it)
		byID[it.ID] = key
		keys = append(keys, key)
		// A job its workstream hides drops its events exactly as a job gone
		// from the floor does (job_access.go).
		hidden[it.ID] = !sight(it)
	}
	allow, filter := h.repoAccess(r, keys)
	out := make([]record.Event, 0, len(events))
	for _, event := range events {
		if event.Job == 0 && strings.HasPrefix(event.Object, "repo:") && !h.repoVisible(r, strings.TrimPrefix(event.Object, "repo:")) {
			continue
		}
		if event.Job == 0 && event.Kind == record.ReposChanged && event.Object == "factory" {
			continue
		}
		if event.Job != 0 && hidden[event.Job] {
			continue
		}
		if event.Job == 0 || !filter || allow[byID[event.Job]] {
			out = append(out, event)
		}
	}
	return out
}

// viewerWantsTick drops a changed tick that names a job this caller cannot
// see. A "*" tick still wakes a re-read: the read itself is filtered, and
// the tick does not name a repository.
func (h *Handler) viewerWantsTick(r *http.Request, data string) bool {
	if _, filter := h.repoAccess(r, nil); !filter && !h.workstreamsMatter() {
		return true
	}
	data = strings.TrimSpace(data)
	if data == "*" || data == "" {
		return true
	}
	id, err := strconv.Atoi(data)
	if err != nil || h.seam.Load == nil {
		return false
	}
	snap, err := h.seam.Load()
	if err != nil {
		return false
	}
	for _, it := range snap.Items {
		if it.ID == id {
			return h.jobReadable(r, it)
		}
	}
	return false
}

// readableJobs lists jobs with the same repository and project checks as the floor.
func (h *Handler) readableJobs(r *http.Request) ([]factory.Item, error) {
	items, err := h.config.Store.List()
	if err != nil || h.mode() == api.FactorySolo {
		return items, err
	}
	visible, _, _ := h.forViewer(r, factory.Snapshot{Items: items})
	return visible.Items, nil
}

// readableJobIDs keeps the stored order without changing the stored membership.
func (h *Handler) readableJobIDs(r *http.Request, ids []int, items []factory.Item) []int {
	if h.mode() == api.FactorySolo {
		return ids
	}
	readable := make(map[int]bool, len(items))
	for _, it := range items {
		readable[it.ID] = true
	}
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if readable[id] {
			out = append(out, id)
		}
	}
	return out
}

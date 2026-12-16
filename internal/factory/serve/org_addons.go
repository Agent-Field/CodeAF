package serve

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── ORGANIZATION ADD-ONS ───────────────────────────────────────────────────
//
// An organization can announce operator-configured web apps to its signed-in
// members on GET /v1/org and mint single-use handoff codes at
// POST /v1/addons/{id}/code. An add-on server redeems the code at
// POST /v1/addons/redeem using the shared CODEAF_ORG_ADDON_TOKEN bearer
// without ever seeing the member's organization session credential.

const (
	addonRedeemPath         = "/v1/addons/redeem"
	addonCodeTTL            = 60 * time.Second
	addonCodesPerPersonMax  = 20
	addonCodeBytes          = 32
	addonRedeemBodyLimit    = 4096
	addonTokenMinLen        = 32
	addonRedeemAddrFailures = 10
)

var (
	orgAddonIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	orgAddonIconPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$`)
)

type registeredAddon struct {
	addon  api.OrgAddon
	origin string
}

type addonCodeRecord struct {
	hash      [sha256.Size]byte
	addonID   string
	handle    string
	name      string
	avatarURL string
	sessionID string
	createdAt time.Time
	expiresAt time.Time
}

type addonCodeStore struct {
	mu       sync.Mutex
	byHash   map[[sha256.Size]byte]addonCodeRecord
	byPerson map[string][][sha256.Size]byte
}

// addonRedeemGuard throttles failed bearer attempts on POST /v1/addons/redeem
// per client address using the same bounded bucket and backoff model as
// password_throttle.go.
type addonRedeemGuard struct {
	mu       sync.Mutex
	addrs    *throttle
	saidFull time.Time
	logf     func(format string, args ...any)
}

func newAddonRedeemGuard() *addonRedeemGuard {
	return &addonRedeemGuard{
		addrs: newThrottle("add-on redeem address", addonRedeemAddrFailures, true),
		logf:  log.Printf,
	}
}

func (g *addonRedeemGuard) admit(addr string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.addrs.take(addr, now) {
		return true
	}
	if g.addrs.full && now.Sub(g.saidFull) >= throttleFullEvery {
		g.saidFull = now
		g.logf("org add-ons: redeem throttle set is full (%d keys, all backing off); refusing until some recover", g.addrs.most)
	}
	return false
}

func (g *addonRedeemGuard) bearerFailed(addr string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.addrs.failed(addr, now)
}

func (g *addonRedeemGuard) bearerOK(addr string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.addrs.refund(addr, now)
}

func (h *Handler) addonRedeemThrottler() *addonRedeemGuard {
	h.addonGuardOnce.Do(func() {
		h.addonGuard = newAddonRedeemGuard()
	})
	return h.addonGuard
}

// ParseOrgAddons parses a JSON array of organization add-ons and returns only
// valid entries, logging one line for malformed JSON or each skipped entry.
func ParseOrgAddons(raw string, logf func(string, ...any)) []api.OrgAddon {
	if logf == nil {
		logf = log.Printf
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var entries []api.OrgAddon
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		logf("org add-ons: skipped invalid CODEAF_ORG_ADDONS JSON: %v", err)
		return nil
	}
	return ValidateOrgAddons(entries, logf)
}

// ValidateOrgAddons filters entries against the add-on schema and uniqueness
// rules, logging one line per skipped entry.
func ValidateOrgAddons(entries []api.OrgAddon, logf func(string, ...any)) []api.OrgAddon {
	if logf == nil {
		logf = log.Printf
	}
	if len(entries) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(entries))
	valid := make([]api.OrgAddon, 0, len(entries))
	for i, entry := range entries {
		if !orgAddonIDPattern.MatchString(entry.ID) {
			logf("org add-on[%d] skipped: id %q must match ^[a-z0-9][a-z0-9-]{0,31}$", i, entry.ID)
			continue
		}
		if seen[entry.ID] {
			logf("org add-on[%d] (%q) skipped: duplicate id", i, entry.ID)
			continue
		}
		name := strings.TrimSpace(entry.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > 40 || hasControlRune(name) {
			logf("org add-on[%d] (%q) skipped: name must be 1..40 printable characters", i, entry.ID)
			continue
		}
		icon := strings.TrimSpace(entry.Icon)
		if icon != "" && !orgAddonIconPattern.MatchString(icon) {
			logf("org add-on[%d] (%q) skipped: icon must be a short identifier", i, entry.ID)
			continue
		}
		rawURL := strings.TrimSpace(entry.URL)
		if _, err := validateOrgAddonURL(rawURL); err != nil {
			logf("org add-on[%d] (%q) skipped: %v", i, entry.ID, err)
			continue
		}
		seen[entry.ID] = true
		valid = append(valid, api.OrgAddon{ID: entry.ID, Name: name, Icon: icon, URL: rawURL})
	}
	if len(valid) == 0 {
		return nil
	}
	return valid
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validateOrgAddonURL(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("url must be an absolute web address")
	}
	if u.User != nil {
		return "", errors.New("url must not contain credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	switch scheme {
	case "https":
	case "http":
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return "", errors.New("http url is allowed only for localhost, 127.0.0.1 or ::1")
		}
	default:
		return "", errors.New("url scheme must be https (or http for localhost/127.0.0.1/::1)")
	}
	return addonOrigin(u), nil
}

func addonOrigin(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port != "" && !((scheme == "https" && port == "443") || (scheme == "http" && port == "80")) {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host
}

func (h *Handler) initOrgAddons() {
	tok := strings.TrimSpace(h.config.OrgAddonToken)
	if tok != "" && len(tok) < addonTokenMinLen {
		log.Printf("org add-ons: CODEAF_ORG_ADDON_TOKEN is shorter than %d characters; add-on sign-in disabled", addonTokenMinLen)
		tok = ""
	}
	h.addonToken = tok
	valid := ValidateOrgAddons(h.config.OrgAddons, nil)
	if len(valid) == 0 {
		return
	}
	h.addons = valid
	h.addonsByID = make(map[string]registeredAddon, len(valid))
	for _, a := range valid {
		origin, err := validateOrgAddonURL(a.URL)
		if err != nil {
			continue
		}
		h.addonsByID[a.ID] = registeredAddon{addon: a, origin: origin}
	}
}

func (h *Handler) orgAddonRoutes() {
	h.route("/v1/addons/{id}/code", map[string]http.HandlerFunc{http.MethodPost: h.mintAddonCode})
}

// orgAddonsFor returns the configured add-ons for signed-in organization
// members (people, named admins and the owner) and nil for guests, bots or
// organizations with no add-ons configured.
func (h *Handler) orgAddonsFor(r *http.Request) []api.OrgAddon {
	if len(h.addons) == 0 || isBotCall(r) {
		return nil
	}
	if session, ok := h.credential(r); ok {
		if session.profile != nil && h.isGuest(session.profile.Handle) {
			return nil
		}
		if session.profile != nil || h.isOperator(r) {
			return append([]api.OrgAddon(nil), h.addons...)
		}
		return nil
	}
	if h.loopbackOwner(r) {
		return append([]api.OrgAddon(nil), h.addons...)
	}
	return nil
}

// mintAddonCode is POST /v1/addons/{id}/code: mints a single-use, 60-second
// handoff code bound to the add-on, member handle and live session id.
func (h *Handler) mintAddonCode(w http.ResponseWriter, r *http.Request) {
	if isBotCall(r) {
		h.fail(w, http.StatusForbidden, botRouteRefused)
		return
	}
	session, ok := h.credential(r)
	if !ok || session.profile == nil || session.id == "" || session.id == session.tokenID {
		h.fail(w, http.StatusForbidden, "signing in to an add-on requires a signed-in member session")
		return
	}
	handle := factory.NormalizeHandle(session.profile.Handle)
	if handle == "" {
		h.fail(w, http.StatusForbidden, "signing in to an add-on requires a signed-in member session")
		return
	}
	if h.isGuest(handle) {
		h.fail(w, http.StatusForbidden, guestRefusal)
		return
	}
	id := r.PathValue("id")
	addon, found := h.addonsByID[id]
	if !found {
		h.fail(w, http.StatusNotFound, "add-on not found")
		return
	}
	var raw [addonCodeBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		h.fail(w, http.StatusInternalServerError, "could not mint add-on sign-in code")
		return
	}
	code := base64.RawURLEncoding.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(code))
	now := h.now()
	rec := addonCodeRecord{
		hash:      hash,
		addonID:   addon.addon.ID,
		handle:    handle,
		name:      session.profile.Name,
		avatarURL: session.profile.AvatarURL,
		sessionID: session.id,
		createdAt: now,
		expiresAt: now.Add(addonCodeTTL),
	}
	h.storeAddonCode(rec, now)
	h.write(w, http.StatusOK, api.OrgAddonCode{
		Code:      code,
		ExpiresIn: int(addonCodeTTL / time.Second),
		Origin:    addon.origin,
	})
}

func (h *Handler) storeAddonCode(rec addonCodeRecord, now time.Time) {
	h.addonCodes.mu.Lock()
	defer h.addonCodes.mu.Unlock()
	if h.addonCodes.byHash == nil {
		h.addonCodes.byHash = make(map[[sha256.Size]byte]addonCodeRecord)
		h.addonCodes.byPerson = make(map[string][][sha256.Size]byte)
	}
	// Prune ALL expired codes across every person so stale entries cannot linger.
	for person, queue := range h.addonCodes.byPerson {
		kept := queue[:0]
		for _, k := range queue {
			if existing, ok := h.addonCodes.byHash[k]; ok && now.Before(existing.expiresAt) {
				kept = append(kept, k)
			} else {
				delete(h.addonCodes.byHash, k)
			}
		}
		if len(kept) == 0 {
			delete(h.addonCodes.byPerson, person)
		} else {
			h.addonCodes.byPerson[person] = kept
		}
	}
	for k, existing := range h.addonCodes.byHash {
		if !now.Before(existing.expiresAt) {
			delete(h.addonCodes.byHash, k)
		}
	}
	kept := h.addonCodes.byPerson[rec.handle]
	for len(kept) >= addonCodesPerPersonMax {
		oldest := kept[0]
		kept = kept[1:]
		delete(h.addonCodes.byHash, oldest)
	}
	kept = append(kept, rec.hash)
	h.addonCodes.byPerson[rec.handle] = kept
	h.addonCodes.byHash[rec.hash] = rec
}

func (h *Handler) takeAddonCode(code string) (addonCodeRecord, bool) {
	hash := sha256.Sum256([]byte(code))
	h.addonCodes.mu.Lock()
	defer h.addonCodes.mu.Unlock()
	rec, ok := h.addonCodes.byHash[hash]
	if !ok {
		return addonCodeRecord{}, false
	}
	delete(h.addonCodes.byHash, hash)
	queue := h.addonCodes.byPerson[rec.handle]
	for i, k := range queue {
		if k == hash {
			queue = append(queue[:i], queue[i+1:]...)
			break
		}
	}
	if len(queue) == 0 {
		delete(h.addonCodes.byPerson, rec.handle)
	} else {
		h.addonCodes.byPerson[rec.handle] = queue
	}
	return rec, true
}

// redeemAddonCode is POST /v1/addons/redeem: authenticates the add-on server
// via CODEAF_ORG_ADDON_TOKEN, consumes the single-use code, verifies the
// member's session is still live, and returns the member's identity and role.
func (h *Handler) redeemAddonCode(w http.ResponseWriter, r *http.Request) {
	if h.addonToken == "" {
		h.write(w, http.StatusServiceUnavailable, map[string]string{"error": "add-on sign-in not configured"})
		return
	}
	addr := throttleAddr(clientOf(r).addr)
	now := h.now()
	guard := h.addonRedeemThrottler()
	if !guard.admit(addr, now) {
		log.Printf("org add-ons: redeem failed from %s: rate_limited", addr)
		h.write(w, http.StatusTooManyRequests, map[string]string{"error": "too_many_requests"})
		return
	}
	got := bearer(r)
	if got == "" || !h.sameSecret(h.addonToken, sha256.Sum256([]byte(got))) {
		guard.bearerFailed(addr, now)
		reason := "invalid_bearer"
		if got == "" {
			reason = "missing_bearer"
		}
		log.Printf("org add-ons: redeem failed from %s: %s", addr, reason)
		w.Header().Set("WWW-Authenticate", `Bearer realm="factory"`)
		h.write(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	guard.bearerOK(addr, now)
	var req api.OrgAddonRedeemRequest
	limited := io.LimitReader(r.Body, addonRedeemBodyLimit+1)
	body, err := io.ReadAll(limited)
	if err != nil || len(body) > addonRedeemBodyLimit || json.Unmarshal(body, &req) != nil {
		log.Printf("org add-ons: redeem failed from %s: invalid_body", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	if req.AddonID == "" || req.Code == "" {
		log.Printf("org add-ons: redeem failed from %s: invalid_body", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	rec, ok := h.takeAddonCode(req.Code)
	if !ok {
		log.Printf("org add-ons: redeem failed from %s: unknown_code", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	if !now.Before(rec.expiresAt) {
		log.Printf("org add-ons: redeem failed from %s: expired_code", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	if rec.addonID != req.AddonID {
		log.Printf("org add-ons: redeem failed from %s: addon_mismatch", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	profile, live := h.sessionStillLive(rec.handle, rec.sessionID)
	if !live {
		log.Printf("org add-ons: redeem failed from %s: session_revoked", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	if !h.teamAllows(rec.handle) || h.isGuest(rec.handle) {
		log.Printf("org add-ons: redeem failed from %s: member_ineligible", addr)
		h.write(w, http.StatusBadRequest, map[string]string{"error": "invalid_code"})
		return
	}
	name := profile.Name
	if name == "" {
		name = rec.name
	}
	avatarURL := profile.AvatarURL
	if avatarURL == "" {
		avatarURL = rec.avatarURL
	}
	teams := h.Membership().TeamsOf(rec.handle)
	if teams == nil {
		teams = []string{}
	}
	h.write(w, http.StatusOK, api.OrgAddonRedeemResponse{
		Handle:    rec.handle,
		Name:      name,
		AvatarURL: avatarURL,
		Role:      h.personRoleWord(r, rec.handle),
		Teams:     teams,
	})
}

// sessionStillLive reports whether handle's sessionID is still present and
// usable in h.sessions.
func (h *Handler) sessionStillLive(handle, sessionID string) (api.Profile, bool) {
	h.sessions.mu.Lock()
	defer h.sessions.mu.Unlock()
	if h.sessions.err != nil {
		return api.Profile{}, false
	}
	for _, s := range h.sessions.ids {
		if s.id == sessionID && factory.NormalizeHandle(profileHandle(s)) == handle {
			if !h.sessionUsable(s) {
				return api.Profile{}, false
			}
			if s.profile != nil {
				return *s.profile, true
			}
			return api.Profile{Handle: handle}, true
		}
	}
	return api.Profile{}, false
}

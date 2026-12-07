package serve

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// ── AFI'S PROPOSED MOVES: ONE PRICED PASS (W14) ────────────────────────────
//
// A person asks Afi where the unfiled chats and files in their own space
// belong. The quote names the price before anything is spent, bound to a
// digest of exactly what the pass reads; the paid call reserves that price,
// asks the organization's model once, and answers proposals only for items
// and projects it was given. Nothing moves here: each proposal is applied by
// the existing chat move and file link actions, with their own checks.

const (
	organizeSuggestItemsMost    = 30
	organizeSuggestProjectsMost = 40
	// OrganizeSuggestMaxTokens bounds the proposals' answer.
	OrganizeSuggestMaxTokens = 1200
)

var errOrganizeSuggestRoute = errors.New("this server has no Afi model route for proposed moves")

type organizeInput struct {
	source   factory.OrgWorkstream
	items    []api.OrganizeSuggestion // To empty
	projects []factory.OrgWorkstream
	text     string
	digest   string
}

// organizeSuggestInput is what a pass over v's own space would read.
func (h *Handler) organizeSuggestInput(v Viewer, sourceID string) (organizeInput, error) {
	var in organizeInput
	st := h.config.Store
	source, found, err := st.Workstream(sourceID)
	if err != nil {
		return in, err
	}
	if !found || !source.Space || source.Owner.Kind != factory.ShareToPerson || source.Owner.ID != v.Handle || !v.canSee(source) {
		return in, errOrganizeMissing
	}
	in.source = source
	chats, err := st.Resources(chatKind)
	if err != nil {
		return in, err
	}
	for _, chat := range chats {
		if chat.Owner.ID != v.Handle || chat.Parent != workstreamResource(source).ref || !chatLocationValid(chat) ||
			!can(v, h.resourceItem(chat, source), acl.VerbView) {
			continue
		}
		in.items = append(in.items, api.OrganizeSuggestion{Kind: "chat", ID: chat.ID, Name: firstNonEmpty(chat.Label, chat.ID)})
	}
	files, err := st.WorkstreamFiles(source.ID)
	if err != nil {
		return in, err
	}
	for _, f := range files {
		if f.DeletedAt != nil {
			continue
		}
		switch f.Kind {
		case factory.FileDocument, factory.FileUpload, factory.FileLink:
			in.items = append(in.items, api.OrganizeSuggestion{Kind: "file", ID: f.ID, Name: f.Name})
		}
	}
	slices.SortFunc(in.items, func(a, b api.OrganizeSuggestion) int { return strings.Compare(a.Kind+a.ID, b.Kind+b.ID) })
	if len(in.items) > organizeSuggestItemsMost {
		in.items = in.items[:organizeSuggestItemsMost]
	}
	all, err := st.Workstreams()
	if err != nil {
		return in, err
	}
	for _, ws := range all {
		if ws.Space || ws.ArchivedAt != nil || !v.canWrite(ws) {
			continue
		}
		in.projects = append(in.projects, ws)
	}
	slices.SortFunc(in.projects, func(a, b factory.OrgWorkstream) int { return strings.Compare(a.ID, b.ID) })
	if len(in.projects) > organizeSuggestProjectsMost {
		in.projects = in.projects[:organizeSuggestProjectsMost]
	}
	type line struct {
		Kind, ID, Name string `json:",omitempty"`
		Purpose        string `json:",omitempty"`
	}
	var b strings.Builder
	b.WriteString("PROJECTS\n")
	for _, ws := range in.projects {
		raw, _ := json.Marshal(line{ID: ws.ID, Name: ws.Name, Purpose: clipRunes(ws.Purpose, 200)})
		b.Write(raw)
		b.WriteByte('\n')
	}
	b.WriteString("UNFILED\n")
	for _, it := range in.items {
		raw, _ := json.Marshal(line{Kind: it.Kind, ID: it.ID, Name: clipRunes(it.Name, 120)})
		b.Write(raw)
		b.WriteByte('\n')
	}
	in.text = b.String()
	sum := sha256.Sum256([]byte(in.text))
	in.digest = hex.EncodeToString(sum[:])
	return in, nil
}

func clipRunes(s string, n int) string {
	if r := []rune(strings.TrimSpace(s)); len(r) > n {
		return string(r[:n])
	}
	return strings.TrimSpace(s)
}

// organizeSuggestPrice is the most one pass may cost at price (per million).
func organizeSuggestPrice(price factory.AfiPrice, input string) float64 {
	return (max(price.Prompt, price.Input)*float64(len(input)+2048) + price.Completion*OrganizeSuggestMaxTokens) / 1e6
}

func (h *Handler) organizeSuggestRoutes() {
	h.route("/v1/organize/suggest/quote", map[string]http.HandlerFunc{http.MethodPost: h.quoteOrganizeSuggest})
	h.route("/v1/organize/suggest", map[string]http.HandlerFunc{http.MethodPost: h.runOrganizeSuggest})
}

func (h *Handler) organizeSuggestServed() bool {
	return h.config.OrganizeSuggestRun != nil && h.config.AfiBriefModel != nil && h.config.AfiBriefPrice != nil && h.orgModelKey() != ""
}

func (h *Handler) quoteOrganizeSuggest(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	if v.Agent != nil {
		h.fail(w, http.StatusForbidden, "only a person asks for proposed moves")
		return
	}
	if !h.organizeSuggestServed() {
		h.fail(w, http.StatusConflict, errOrganizeSuggestRoute.Error())
		return
	}
	var body api.OrganizeSuggestRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	in, err := h.organizeSuggestInput(v, body.Source)
	if h.orgOrganizeFailed(w, err) {
		return
	}
	model := h.config.AfiBriefModel()
	price, err := h.config.AfiBriefPrice(r.Context(), h.orgModelKey(), model)
	usd := organizeSuggestPrice(price, in.text)
	if err != nil || model == "" || !factory.ModelID(model) || price.Prompt < 0 || price.Completion < 0 || !(usd > 0) || math.IsInf(usd, 0) {
		h.fail(w, http.StatusUnprocessableEntity, "the configured model needs a known price")
		return
	}
	if err := h.checkAfiSpend(in.source.ID, v.Handle, true); h.afiSpendPolicyRefused(w, err) || h.failed(w, err) {
		return
	}
	now := h.clock()
	q := store.OrganizeSuggestQuote{ID: "organize_" + rand.Text(), WS: in.source.ID, Person: v.Handle, Digest: in.digest, Model: model, USD: usd, Expires: now.Add(2 * time.Minute)}
	if h.failed(w, h.config.Store.QuoteOrganizeSuggest(q, now)) {
		return
	}
	h.write(w, http.StatusOK, api.OrganizeSuggestQuote{QuoteID: q.ID, Model: model, USD: usd, ExpiresAt: q.Expires, Items: len(in.items), Projects: len(in.projects)})
}

func (h *Handler) runOrganizeSuggest(w http.ResponseWriter, r *http.Request) {
	v, ok := h.orgRoleCaller(w, r)
	if !ok {
		return
	}
	if v.Agent != nil {
		h.fail(w, http.StatusForbidden, "only a person asks for proposed moves")
		return
	}
	if !h.organizeSuggestServed() {
		h.fail(w, http.StatusConflict, errOrganizeSuggestRoute.Error())
		return
	}
	var body api.OrganizeSuggestRequest
	if !h.decode(w, r, &body, false) {
		return
	}
	if !body.Approved || body.QuoteID == "" {
		h.fail(w, http.StatusConflict, store.ErrOrganizeSuggestQuote.Error())
		return
	}
	in, err := h.organizeSuggestInput(v, body.Source)
	if h.orgOrganizeFailed(w, err) {
		return
	}
	if len(in.items) == 0 || len(in.projects) == 0 {
		h.write(w, http.StatusOK, api.OrganizeSuggestions{Suggestions: []api.OrganizeSuggestion{}})
		return
	}
	key := h.orgModelKey()
	q, err := h.config.Store.ReserveOrganizeSuggest(store.OrganizeSuggestQuote{ID: body.QuoteID, WS: in.source.ID, Person: v.Handle, Digest: in.digest}, h.clock(), func(usd float64) error {
		if err := h.checkAfiSpend(in.source.ID, v.Handle, true); err != nil {
			return err
		}
		if limit, spent := h.spaceMonth(in.source.ID); spent+usd >= limit {
			return errSummaryWorkstreamCap
		}
		return h.checkOrgMonthlyCap(usd)
	})
	if errors.Is(err, store.ErrOrganizeSuggestQuote) {
		h.fail(w, http.StatusConflict, err.Error())
		return
	}
	if h.afiSpendPolicyRefused(w, err) || h.summaryRefused(w, err) {
		return
	}
	priceCtx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	price, err := h.config.AfiBriefPrice(priceCtx, key, q.Model)
	cancel()
	// The approved quote is spent only on the model and rates it priced.
	if err != nil || h.config.AfiBriefModel() != q.Model || organizeSuggestPrice(price, in.text) > q.USD {
		_ = h.config.Store.SettleOrganizeSuggest(q, 0)
		h.fail(w, http.StatusConflict, "the model's price moved since the quote: ask for a new one")
		return
	}
	price.QuoteID, price.RunUSD = q.ID, q.USD
	call, cancel := context.WithTimeout(r.Context(), time.Minute)
	text, usd, runErr := h.config.OrganizeSuggestRun(call, key, q.Model, in.text, price)
	cancel()
	if errors.Is(runErr, provider.ErrQuoteUnconfirmed) {
		usd = -1 // keep the full reservation
	}
	if usd > q.USD {
		usd = q.USD
	}
	_ = h.config.Store.SettleOrganizeSuggest(q, usd)
	if runErr != nil {
		h.fail(w, http.StatusBadGateway, "the model did not propose moves")
		return
	}
	out := api.OrganizeSuggestions{Model: q.Model, USD: max(usd, 0), Suggestions: organizeSuggestionsFrom(text, in)}
	h.write(w, http.StatusOK, out)
}

// organizeSuggestionsFrom keeps only proposals naming an item and a project
// the pass was given, one per item.
func organizeSuggestionsFrom(text string, in organizeInput) []api.OrganizeSuggestion {
	text = strings.TrimSpace(text)
	if i, j := strings.Index(text, "["), strings.LastIndex(text, "]"); i >= 0 && j > i {
		text = text[i : j+1]
	}
	var raw []struct {
		ID  string `json:"id"`
		To  string `json:"to"`
		Why string `json:"why"`
	}
	out := []api.OrganizeSuggestion{}
	if json.Unmarshal([]byte(text), &raw) != nil {
		return out
	}
	projects := map[string]string{}
	for _, ws := range in.projects {
		projects[ws.ID] = ws.Name
	}
	seen := map[string]bool{}
	for _, p := range raw {
		name, ok := projects[p.To]
		if !ok || seen[p.ID] {
			continue
		}
		for _, it := range in.items {
			if it.ID == p.ID {
				it.To, it.ToName, it.Why = p.To, name, clipRunes(p.Why, 200)
				out = append(out, it)
				seen[p.ID] = true
				break
			}
		}
	}
	return out
}

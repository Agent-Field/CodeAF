package clientrun

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/effort"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
	"github.com/Agent-Field/codeaf/internal/session"
)

const (
	phoneStartRulesVersion = 2
	phoneStartQuotePeriod  = time.Minute
	phonePromptMax         = 2048
)

type startQuoteReply struct {
	V         int       `json:"v"`
	USD       float64   `json:"usd"`
	Currency  string    `json:"currency"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (r *Runner) phoneStartRules(c Client, version int) any {
	_, drive := r.permits(c.ID)
	kinds := []map[string]any{}
	contexts := []string{"default"}
	if version == 1 || slices.Contains(c.Reads, "agents.list") {
		contexts = append(contexts, "chat")
	}
	if version == 1 || drive {
		kinds = append(kinds, map[string]any{"kind": "agent", "contexts": contexts, "requires_quote": true})
	}
	if version == phoneStartRulesVersion && drive && slices.Contains(c.Methods, clientproto.MethodWork) {
		if _, ok := r.cfg.Engine.(appwire.Crewer); ok && slices.Contains(c.Reads, "agents.list") {
			kinds = append(kinds, map[string]any{"kind": "crew", "contexts": []string{"chat"}, "requires_quote": true, "requires_title": true})
		}
		if _, ok := r.cfg.Engine.(PhoneFactory); ok && phoneFactoryServing(r.cfg.Engine) {
			kinds = append(kinds, map[string]any{"kind": "factory_job", "contexts": []string{"repo"}, "requires_quote": true, "requires_title": true})
		}
	}
	out := map[string]any{
		"v":                 version,
		"default_kind":      "agent",
		"kinds":             kinds,
		"max_prompt_bytes":  phonePromptMax,
		"max_queue_seconds": int(clientproto.CreateLifetime.Seconds()),
	}
	if version == phoneStartRulesVersion {
		out["classification"] = map[string]any{
			"v": 1, "name": "NT6", "default_kind": "agent", "match": "first",
			"normalization": "lowercase_letter_or_number_words",
			"rules": []map[string]any{
				{"kind": "factory_job", "when": "issue_or_pull_request_link", "host": "github.com", "paths": []string{"issues", "pull"}, "requires": "factory"},
				{"kind": "afi", "when": "whole_phrase", "words": []string{"ask afi"}},
				{"kind": "library", "when": "whole_phrase", "words": []string{"ask the library"}},
				{"kind": "factory_job", "when": "whole_phrase_with_issue_or_pull_request_link", "words": []string{"factory job"}, "requires": "factory"},
				{"kind": "deck", "when": "whole_phrase", "words": []string{"deck", "slides", "presentation"}},
				{"kind": "task", "when": "whole_phrase", "words": []string{"task", "todo"}},
			},
		}
	}
	return out
}

func phoneFactoryServing(engine appwire.Engine) bool {
	if observer, ok := engine.(interface{ PhoneFactoryServing() bool }); ok {
		return observer.PhoneFactoryServing()
	}
	return true
}

func decodePhoneStart(raw json.RawMessage) (clientproto.Start, error) {
	var p clientproto.Start
	if strictJSON(raw, &p) != nil || !phoneops.ValidKey(p.Key) ||
		len(p.ContextID) > 128 || len(p.Title) > 200 || len(p.Quote) > 96 || len(p.Prompt) > phonePromptMax {
		return p, clientproto.ErrCall
	}
	return p, nil
}

func (r *Runner) startWorkspace(p clientproto.Start, c Client, listing directory.Listing) (string, string) {
	if p.Kind != "agent" {
		return r.startWorkContext(p, c, listing)
	}
	if p.Title != "" {
		return "", "bad_call"
	}
	if _, ok := effort.Parse(p.Effort); !ok {
		return "", "bad_effort"
	}
	if appwire.CheckChatStart(appwire.ChatStartParams{Destination: r.cfg.Signer.Cert().DeviceID(), Text: p.Prompt, Model: p.Model}) != nil {
		return "", "bad_call"
	}
	if p.ContextID == "default" {
		return "", ""
	}
	id, ok := strings.CutPrefix(p.ContextID, "chat:")
	if !ok || !slices.Contains(c.Reads, "agents.list") || !slices.Contains(r.held(listing), id) {
		return "", "context_denied"
	}
	rows, err := r.cfg.Engine.ListAgents("")
	if err != nil {
		return "", "failed"
	}
	for _, row := range rows {
		if row.ID == id && row.Workspace != "" && !row.FactoryOwned && row.Hosted == nil {
			return row.Workspace, ""
		}
	}
	return "", "context_denied"
}

func (r *Runner) startPrice(p clientproto.Start) (float64, string) {
	if p.Kind == "crew" || p.Kind == "factory_job" {
		return 0, ""
	}
	rows, err := r.cfg.Engine.ListModels()
	if err != nil {
		return 0, "unavailable"
	}
	for _, model := range rows {
		if model.ID != p.Model {
			continue
		}
		usd, err := appwire.EstimateChatStartUSD(model, p.Prompt, 0)
		if err != nil {
			return 0, "price_unknown"
		}
		return usd, ""
	}
	return 0, "model_unavailable"
}

func (r *Runner) quotePhoneStart(c Client, listing directory.Listing, raw json.RawMessage) (any, string) {
	if _, drive := r.permits(c.ID); !drive {
		return nil, "type_denied"
	}
	p, err := decodePhoneStart(raw)
	if err != nil || p.Quote != "" {
		return nil, "bad_call"
	}
	if _, reason := r.startWorkspace(p, c, listing); reason != "" {
		return nil, reason
	}
	usd, reason := r.startPrice(p)
	if reason != "" {
		return nil, reason
	}
	expires := r.cfg.Now().Truncate(phoneStartQuotePeriod).Add(2 * phoneStartQuotePeriod).UTC()
	return startQuoteReply{V: 1, USD: usd, Currency: "USD", Token: r.startToken(c, p, expires.UnixMilli(), usd), ExpiresAt: expires}, ""
}

func (r *Runner) startToken(c Client, p clientproto.Start, expires int64, usd float64) string {
	p.Quote = ""
	key := r.secretKey()
	mac := hmac.New(sha256.New, key[:])
	_, _ = mac.Write(mustJSON(struct {
		Protocol string
		Client   string
		Grant    uint64
		Executor string
		Request  clientproto.Start
		Expires  int64
		USD      float64
	}{"codeaf/phone-start-quote/v1", c.ID, c.Ver, r.cfg.Signer.Cert().DeviceID(), p, expires, usd}))
	return strconv.FormatInt(expires, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (r *Runner) checkPhoneQuote(c Client, p clientproto.Start) (string, string) {
	raw, _, ok := strings.Cut(p.Quote, ".")
	expires, err := strconv.ParseInt(raw, 10, 64)
	if !ok || err != nil {
		return "refused", "quote_required"
	}
	if !r.cfg.Now().Before(time.UnixMilli(expires)) {
		return "expired", "quote_expired"
	}
	if time.UnixMilli(expires).After(r.cfg.Now().Add(2 * phoneStartQuotePeriod)) {
		return "refused", "quote_mismatch"
	}
	usd, reason := r.startPrice(p)
	if reason != "" {
		return "refused", reason
	}
	if want := r.startToken(c, p, expires, usd); !hmac.Equal([]byte(want), []byte(p.Quote)) {
		return "refused", "quote_mismatch"
	}
	return "", ""
}

func (r *Runner) dispatchPhoneStart(ctx context.Context, c Client, listing directory.Listing, call clientproto.CallPlain, receipt *Receipt, lease func(appwire.Agent) error) (phoneops.Result, error) {
	p, err := decodePhoneStart(call.Params)
	if err != nil {
		return phoneops.Result{}, err
	}
	// The quote is part of the idempotent request. The start receipt is replayed
	// before checking quote expiry, so a retry after an accepted turn cannot
	// create a second object or turn an accepted receipt into an expired one.
	return r.phoneJournal().ApplyTracked(c.ID, p.Key, clientproto.MethodStart, mustJSON(p), func() (phoneops.Result, error) {
		refused := func(reason string) (phoneops.Result, error) {
			return phoneops.Result{Kind: p.Kind, State: "refused", Reason: reason}, nil
		}
		if call.NotAfter-call.At > clientproto.CreateLifetime.Milliseconds() {
			return refused("bad_call")
		}
		if r.cfg.Now().UnixMilli() > call.NotAfter {
			return phoneops.Result{Kind: p.Kind, State: "expired", Reason: "expired"}, nil
		}
		if r.cfg.Engine == nil {
			return refused("unavailable")
		}
		workspace, reason := r.startWorkspace(p, c, listing)
		if reason != "" {
			return refused(reason)
		}
		if state, reason := r.checkPhoneQuote(c, p); reason != "" {
			return phoneops.Result{Kind: p.Kind, State: state, Reason: reason}, nil
		}
		if _, drive := r.permits(c.ID); !drive || !r.isClientActive(c.ID) {
			return refused("type_denied")
		}
		if p.Kind != "agent" {
			return r.dispatchWorkStart(ctx, c, listing, p, workspace), nil
		}
		createKey := "phone.start:" + p.Key
		engine := creationRecorder{
			Engine: r.cfg.Engine,
			reserve: func(transcript string) error {
				folder, ok := session.FolderOf(transcript)
				if !ok {
					return clientproto.ErrCall
				}
				receipt.Transcript, receipt.Agent = transcript, filepath.Base(folder)
				return r.keepCreate(*receipt, createKey)
			},
			record: func(a appwire.Agent) error {
				receipt.Agent = a.ID
				if _, drive := r.permits(c.ID); !drive || !r.isClientActive(c.ID) || ctx.Err() != nil {
					return clientproto.ErrCall
				}
				if err := r.keepCreate(*receipt, createKey); err != nil {
					return err
				}
				if err := r.log(*receipt); err != nil {
					return err
				}
				if err := lease(a); err != nil {
					return err
				}
				if _, drive := r.permits(c.ID); !drive || !r.isClientActive(c.ID) || ctx.Err() != nil {
					return clientproto.ErrCall
				}
				return nil
			},
		}
		agent, err := engine.CreateAgent(appwire.CreateAsk{Workspace: workspace, Text: p.Prompt, Model: p.Model, Effort: p.Effort, ClientID: p.Key})
		if err != nil {
			if receipt.Agent != "" {
				return phoneops.Result{Kind: p.Kind, State: "ambiguous", Reason: "delivery_unknown"}, nil
			}
			return refused("create_refused")
		}
		return phoneops.Result{Kind: p.Kind, State: "accepted", ID: agent.ID}, nil
	})
}

func (r *Runner) phoneModels(raw json.RawMessage) (any, string) {
	var p struct {
		After string `json:"after"`
		ID    string `json:"id"`
		Limit int    `json:"limit"`
	}
	if strictJSON(raw, &p) != nil || p.Limit < 0 || p.Limit > 40 || len(p.ID) > 256 || len(p.After) > 256 {
		return nil, "bad_call"
	}
	if p.Limit == 0 {
		p.Limit = 40
	}
	rows, err := r.cfg.Engine.ListModels()
	if err != nil {
		return nil, "failed"
	}
	rows = slices.DeleteFunc(slices.Clone(rows), func(m appwire.Model) bool { return (p.ID != "" && m.ID != p.ID) || m.ID <= p.After })
	slices.SortStableFunc(rows, func(a, b appwire.Model) int { return strings.Compare(a.ID, b.ID) })
	rows = slices.CompactFunc(rows, func(a, b appwire.Model) bool { return a.ID == b.ID })
	n := min(len(rows), p.Limit)
	next := ""
	if n < len(rows) {
		next = rows[n-1].ID
	}
	efforts := []string{"auto"}
	for _, rung := range effort.Rungs {
		efforts = append(efforts, rung.String())
	}
	return map[string]any{"models": rows[:n], "efforts": efforts, "next": next}, ""
}

func (r *Runner) startWorkContext(p clientproto.Start, c Client, listing directory.Listing) (string, string) {
	if !slices.Contains(c.Methods, clientproto.MethodWork) {
		return "", "kind_unavailable"
	}
	if strings.TrimSpace(p.Title) == "" || p.Model != "" || p.Effort != "" && p.Effort != "auto" {
		return "", "bad_call"
	}
	switch p.Kind {
	case "crew":
		if _, ok := r.cfg.Engine.(appwire.Crewer); !ok {
			return "", "kind_unavailable"
		}
		manager, ok := strings.CutPrefix(p.ContextID, "chat:")
		if !ok || !slices.Contains(c.Reads, "agents.list") || !slices.Contains(r.held(listing), manager) {
			return "", "context_denied"
		}
		return manager, ""
	case "factory_job":
		if _, ok := r.cfg.Engine.(PhoneFactory); !ok {
			return "", "kind_unavailable"
		}
		repo, ok := strings.CutPrefix(p.ContextID, "repo:")
		if !ok || repo == "" || strings.IndexFunc(repo, func(r rune) bool { return r <= ' ' }) >= 0 {
			return "", "context_denied"
		}
		return repo, ""
	default:
		return "", "kind_unavailable"
	}
}

func (r *Runner) dispatchWorkStart(ctx context.Context, c Client, listing directory.Listing, p clientproto.Start, target string) phoneops.Result {
	result := phoneops.Result{Kind: p.Kind, State: "accepted"}
	var err error
	switch p.Kind {
	case "crew":
		if r.takeReleased(ctx, listing, target) != nil {
			return phoneops.Result{Kind: p.Kind, State: "refused", Reason: "not_holder"}
		}
		var crew appwire.Crew
		crew, err = r.cfg.Engine.(appwire.Crewer).CrewCreate(appwire.CrewCreate{
			Name: p.Title, Goal: p.Prompt, Agents: []string{target}, Manager: target,
		})
		result.ID = crew.ID
	case "factory_job":
		var id int
		id, err = r.cfg.Engine.(PhoneFactory).PhoneFactoryCreate(ctx, appwire.FactoryJobCreateParams{
			Repo: target, Title: p.Title, Text: p.Prompt, Start: "backlog", Key: phonefeed.Revision([]string{c.ID, p.Key}),
		})
		if refusal := phoneFactoryMissing(err); refusal != nil {
			return phoneops.Result{Kind: p.Kind, State: "refused", Reason: refusal.Code, Message: refusal.Message}
		}
		if id > 0 {
			result.ID = strconv.Itoa(id)
		}
	}
	if err != nil || result.ID == "" {
		result.State, result.Reason = "ambiguous", "delivery_unknown"
	}
	return result
}

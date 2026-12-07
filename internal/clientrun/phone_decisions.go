package clientrun

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

type decisionMemo struct {
	Revision string           `json:"revision"`
	Until    *time.Time       `json:"until,omitempty"`
	Winner   *phoneops.Winner `json:"winner,omitempty"`
}

func (r *Runner) phoneJournal() phoneops.Journal {
	return phoneops.Journal{Root: filepath.Join(r.cfg.Home, "clients", "phone-operations")}
}

func (r *Runner) phoneReceipt(c Client, listing directory.Listing, req clientproto.LiveRequest) (any, string) {
	var p struct {
		Key string `json:"key"`
	}
	if strictJSON(req.Params, &p) != nil || !phoneops.ValidKey(p.Key) {
		return nil, "bad_call"
	}
	result, err := r.phoneJournal().Read(c.ID, p.Key)
	if err != nil {
		return nil, "failed"
	}
	if result.Aside != nil {
		thread := result.Aside
		switch {
		case !r.cfg.Now().Before(thread.Expires):
			return phoneops.Result{State: "expired", Reason: "expired"}, ""
		case strings.HasPrefix(thread.Anchor.ID, phoneLibraryAnchor):
			if !allowsLiveRead(c, "phone.library.ask.quote") {
				return nil, "method_denied"
			}
		case !allowsLiveRead(c, "phone.evidence"):
			return nil, "method_denied"
		case strings.HasPrefix(thread.Anchor.ID, "job:"):
			if !slices.Contains(c.Methods, clientproto.MethodWork) {
				return nil, "method_denied"
			}
		default:
			agent, _, _ := strings.Cut(thread.Anchor.ID, "/")
			if !r.holdsChat(listing, agent) {
				return nil, "not_holder"
			}
		}
	}
	r.labelPhoneWinners(&result)
	return result, ""
}

func (r *Runner) phoneReceipts(c Client, raw json.RawMessage) (any, string) {
	var p phoneops.HistoryParams
	if strictJSON(raw, &p) != nil || p.Limit < 0 || p.Limit > phoneops.MaxHistoryPage {
		return nil, "bad_call"
	}
	page, err := r.phoneJournal().History(c.ID, p, func(method string) bool {
		return slices.Contains(c.Methods, method)
	})
	if errors.Is(err, phoneops.ErrHistoryCursor) {
		return nil, "cursor_reset"
	}
	if err != nil {
		return nil, "failed"
	}
	return page, ""
}

func decodeDecisionBatch(raw json.RawMessage) (phoneops.Batch, error) {
	var batch phoneops.Batch
	if strictJSON(raw, &batch) != nil || !phoneops.ValidKey(batch.Key) || batch.NotAfter != 0 || len(batch.Items) == 0 || len(batch.Items) > phoneops.MaxBatch {
		return batch, clientproto.ErrCall
	}
	return batch, nil
}

func (r *Runner) dispatchPhoneDecisions(ctx context.Context, c Client, listing directory.Listing, call clientproto.CallPlain) (phoneops.Result, error) {
	batch, err := decodeDecisionBatch(call.Params)
	if err != nil {
		return phoneops.Result{}, err
	}
	return r.phoneJournal().ApplyTracked(c.ID, batch.Key, clientproto.MethodDecision, mustJSON(batch), func() (phoneops.Result, error) {
		out := phoneops.Result{State: "accepted", Items: make([]phoneops.Result, 0, len(batch.Items))}
		for _, item := range batch.Items {
			if r.cfg.Now().UnixMilli() > call.NotAfter {
				out.Items = append(out.Items, phoneops.Result{ID: item.ID, State: "expired", Reason: "expired"})
				continue
			}
			asideID := item.AsideID
			item, ok := r.phoneJournal().LinkAside(c.ID, item, r.cfg.Now())
			if !ok {
				out.Items = append(out.Items, phoneops.Result{ID: item.ID, State: "refused", Reason: "aside_unavailable"})
				continue
			}
			var result phoneops.Result
			var err error
			if strings.HasPrefix(item.ID, "job:") {
				result, err = r.applyPersonalFactoryDecision(ctx, c, item, batch.Key, call)
			} else {
				result, err = r.applyPhoneDecision(ctx, c, listing, item, call.FaceID)
			}
			if err != nil {
				return phoneops.Result{}, err
			}
			if result.State == "accepted" {
				result.AsideID = asideID
			}
			out.Items = append(out.Items, result)
		}
		return out, nil
	})
}

func (r *Runner) applyPersonalFactoryDecision(ctx context.Context, c Client, item phoneops.Decision, key string, call clientproto.CallPlain) (phoneops.Result, error) {
	refuse := func(reason string) (phoneops.Result, error) {
		return phoneops.Result{ID: item.ID, State: "refused", Reason: reason}, nil
	}
	if _, drive := r.permits(c.ID); !drive || !r.isClientActive(c.ID) || !slices.Contains(c.Methods, clientproto.MethodWork) {
		return refuse("method_denied")
	}
	factory, ok := r.cfg.Engine.(PhoneFactory)
	if !ok {
		return refuse("unavailable")
	}
	if !call.FaceID {
		return refuse(clientproto.ReasonNeedsFaceID)
	}
	idWord, ok := strings.CutSuffix(strings.TrimPrefix(item.ID, "job:"), ":decision")
	if id, err := strconv.Atoi(idWord); !ok || err != nil || id < 1 || len(item.Revision) != 32 {
		return refuse("bad_call")
	}
	expires := min(call.NotAfter, r.cfg.Now().Add(time.Hour).UnixMilli())
	result, err := factory.PhoneFactoryDecide(ctx, phoneops.Batch{Key: phonefeed.Revision([]string{c.ID, key, item.ID, item.Revision, item.Action, item.Option, item.Text}), NotAfter: expires, Items: []phoneops.Decision{item}})
	if err != nil {
		return phoneops.Result{ID: item.ID, State: "ambiguous", Reason: "delivery_unknown"}, nil
	}
	if len(result.Items) != 1 {
		return refuse("action_refused")
	}
	return result.Items[0], nil
}

var errDecisionStale = errors.New("phone decision revision changed")

func (r *Runner) applyPhoneDecision(ctx context.Context, c Client, listing directory.Listing, item phoneops.Decision, faceID bool) (phoneops.Result, error) {
	refuse := func(reason string) (phoneops.Result, error) {
		return phoneops.Result{ID: item.ID, State: "refused", Reason: reason}, nil
	}
	agent, id, ok := strings.Cut(item.ID, "/")
	if !ok || id == "" || len(item.ID) > 256 || len(item.Revision) != 32 {
		return refuse("bad_call")
	}
	if !r.isClientActive(c.ID) {
		return refuse("grant_unavailable")
	}
	if _, drive := r.permits(c.ID); !drive {
		return refuse(clientproto.ReasonTypeDenied)
	}
	if !r.holdsChat(listing, agent) {
		return refuse(clientproto.ReasonNotHolder)
	}
	if err := r.takeReleased(ctx, listing, agent); err != nil {
		if errors.Is(err, errNotTaken) {
			return refuse(clientproto.ReasonNotHolder)
		}
		return phoneops.Result{}, err
	}
	asks, err := r.listChatAsks(agent)
	if err != nil && !errors.Is(err, errNotHolderAsk) {
		return phoneops.Result{}, err
	}
	var current *appwire.Ask
	for _, ask := range asks {
		if ask.ID == id {
			current = &ask
			break
		}
	}
	memo := r.decisionMemo(item.ID)
	stale := func() (phoneops.Result, error) {
		result := phoneops.Result{ID: item.ID, State: "stale", Reason: "revision_changed"}
		if current != nil {
			result.Revision = r.phoneDecisionRevision(item.ID, *current)
		}
		result.Winner = r.phoneDecisionWinner(item.ID, memo, current)
		return result, nil
	}
	if current == nil || item.Revision != r.phoneDecisionRevision(item.ID, *current) || (memo.Winner != nil && memo.Revision == personalDecisionRevision(*current)) {
		return stale()
	}
	if current.Secret != nil {
		return refuse("secret_input")
	}
	if current.Irreversible && !faceID {
		return refuse(clientproto.ReasonNeedsFaceID)
	}

	switch item.Action {
	case "snooze":
		now := r.cfg.Now()
		if item.Until == nil || !item.Until.After(now) || item.Until.After(now.Add(30*24*time.Hour)) ||
			item.Option != "" || item.Text != "" || item.Scope != "" {
			return refuse("bad_call")
		}
		memo = decisionMemo{Revision: personalDecisionRevision(*current), Until: item.Until}
		if err := r.saveDecisionMemo(item.ID, memo); err != nil {
			return phoneops.Result{}, err
		}
	case "answer":
		if item.Until != nil || (strings.TrimSpace(item.Option) == "" && strings.TrimSpace(item.Text) == "") {
			return refuse("bad_call")
		}
		if item.Option != "" && !slices.ContainsFunc(current.Options, func(o appwire.AskOption) bool { return o.ID == item.Option }) {
			return refuse("option_denied")
		}
		if item.Scope != "" && (item.Option != appwire.OptionAlways || !slices.Contains(current.Scopes, item.Scope)) {
			return refuse("scope_denied")
		}
		talker, ok := r.cfg.Engine.(appwire.Talker)
		if !ok {
			return refuse("unavailable")
		}
		check := func(asks []appwire.Ask) error {
			if len(asks) != 1 || asks[0].ID != id || r.phoneDecisionRevision(item.ID, asks[0]) != item.Revision || asks[0].Secret != nil {
				return errDecisionStale
			}
			return requireFaceID(asks, faceID)
		}
		err := talker.AnswerAskWith(agent, id, appwire.AskAnswer{Option: item.Option, Text: item.Text, Scope: item.Scope, BatchItem: id, BeforeResolve: check, BeforeCommit: check})
		if errors.Is(err, errDecisionStale) || isAppwireNotFound(err) {
			return stale()
		}
		if errors.Is(err, errNeedsFaceID) {
			return refuse(clientproto.ReasonNeedsFaceID)
		}
		if err != nil {
			return refuse("answer_refused")
		}
		memo = decisionMemo{Revision: personalDecisionRevision(*current), Winner: &phoneops.Winner{Option: item.Option, Text: phonefeed.DisplayText(item.Text, 512), Actor: r.phoneActorLabel(c.ID), ActorID: c.ID, At: r.cfg.Now().UTC(), Source: "phone"}}
		if err := r.saveDecisionMemo(item.ID, memo); err != nil {
			return phoneops.Result{}, err
		}
	default:
		return refuse("action_denied")
	}
	return phoneops.Result{ID: item.ID, State: "accepted"}, nil
}

func (r *Runner) decisionMemo(id string) decisionMemo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state.Decisions[id]
}

func (r *Runner) saveDecisionMemo(id string, memo decisionMemo) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Decisions == nil {
		r.state.Decisions = map[string]decisionMemo{}
	}
	old, ok := r.state.Decisions[id]
	r.state.Decisions[id] = memo
	if err := r.save(); err != nil {
		if ok {
			r.state.Decisions[id] = old
		} else {
			delete(r.state.Decisions, id)
		}
		return err
	}
	return nil
}

func (r *Runner) phoneDecisionRevision(id string, ask appwire.Ask) string {
	rev := personalDecisionRevision(ask)
	memo := r.decisionMemo(id)
	if memo.Revision == rev && memo.Until != nil && r.cfg.Now().Before(*memo.Until) {
		return phonefeed.Revision(struct {
			Ask   string
			Until int64
		}{rev, memo.Until.UnixMilli()})
	}
	return rev
}

func (r *Runner) phoneDecisionWinner(id string, memo decisionMemo, current *appwire.Ask) *phoneops.Winner {
	if current != nil && current.Secret != nil {
		return nil
	}
	if memo.Winner != nil && (current == nil || memo.Revision == personalDecisionRevision(*current)) {
		return r.labelPhoneWinner(memo.Winner)
	}
	inbox, ok := r.cfg.Engine.(appwire.Inboxer)
	if !ok {
		return nil
	}
	items, _, err := inbox.ListInbox(appwire.InboxDone, "")
	if err != nil {
		return nil
	}
	for _, item := range items {
		if item.ID == id && item.Answered != nil && item.Ask.Secret == nil && item.Answered.By != appwire.ResolvedNoLongerNeeded {
			answer := item.Answered
			source := answer.Where
			if source == "" {
				source = "inbox"
			}
			return r.labelPhoneWinner(&phoneops.Winner{Option: answer.Option, Text: phonefeed.DisplayText(answer.Text, 512), Actor: answer.By, At: answer.At, Source: source})
		}
	}
	return nil
}

func (r *Runner) phoneActorLabel(id string) string {
	device := ""
	if r.cfg.ClientLabel != nil {
		device = r.cfg.ClientLabel(id)
	}
	if device == "" || device == id {
		device = "Phone"
	}
	return r.personalActorLabel(device)
}

func (r *Runner) personalActorLabel(device string) string {
	person := strings.TrimSpace(r.cfg.PersonName)
	if person == "" {
		person = "You"
	}
	return phonefeed.DisplayText(person, 120) + " · " + phonefeed.DisplayText(device, 120)
}

func (r *Runner) labelPhoneWinner(winner *phoneops.Winner) *phoneops.Winner {
	if winner == nil || winner.ActorID != "" {
		return winner
	}
	// Existing Personal receipts stored a raw phone device ID in actor.
	out := *winner
	raw, prefixed := strings.CutPrefix(out.Actor, "dev_")
	if _, err := hex.DecodeString(raw); prefixed && len(raw) == 32 && err == nil {
		out.ActorID, out.Actor = out.Actor, r.phoneActorLabel(out.Actor)
	} else if out.Actor == appwire.ClosedByApp {
		name := r.cfg.Name
		if name == "" {
			name = "Computer"
		}
		out.Actor = r.personalActorLabel(name)
	}
	return &out
}

func (r *Runner) labelPhoneWinners(result *phoneops.Result) {
	result.Winner = r.labelPhoneWinner(result.Winner)
	for i := range result.Items {
		r.labelPhoneWinners(&result.Items[i])
	}
}

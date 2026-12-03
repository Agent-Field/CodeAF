package clientrun

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
	"github.com/Agent-Field/codeaf/internal/directory"
	"github.com/Agent-Field/codeaf/internal/phoneaside"
	"github.com/Agent-Field/codeaf/internal/phonefeed"
	"github.com/Agent-Field/codeaf/internal/phoneops"
)

type phoneFactoryEvidence interface {
	PhoneFactoryEvidence(context.Context, phoneaside.Anchor) (phoneaside.Evidence, error)
}

func (r *Runner) personalEvidence(ctx context.Context, c Client, listing directory.Listing, a phoneaside.Anchor) (phoneaside.Evidence, error) {
	if !a.Valid() {
		return phoneaside.Evidence{}, phoneaside.ErrInput
	}
	if strings.HasPrefix(a.ID, "job:") && slices.Contains(c.Methods, clientproto.MethodWork) {
		f, ok := r.cfg.Engine.(phoneFactoryEvidence)
		if ok {
			return f.PhoneFactoryEvidence(ctx, a)
		}
	}
	inbox, ok := r.cfg.Engine.(appwire.Inboxer)
	if !ok || !slices.Contains(c.Reads, "inbox.list") {
		return phoneaside.Evidence{}, phoneaside.ErrMissing
	}
	held := r.held(listing)
	for _, state := range []string{appwire.InboxWaiting, appwire.InboxLater, appwire.InboxDone} {
		rows, _, err := inbox.ListInbox(state, "")
		if err != nil {
			return phoneaside.Evidence{}, err
		}
		for _, row := range rows {
			if row.ID != a.ID || !slices.Contains(held, row.Ask.Agent) || row.Ask.Secret != nil {
				continue
			}
			if r.phoneDecisionRevision(row.ID, row.Ask) != a.Revision {
				return phoneaside.Evidence{}, phoneaside.ErrStale
			}
			ref := phonefeed.Ref{Kind: "chat", ID: row.Ask.Agent}
			facts := []phoneaside.Fact{{Ref: ref, Text: row.Ask.Reason}, {Ref: ref, Text: row.Ask.Detail}}
			if ev := row.Ask.Evidence; ev != nil {
				for _, line := range ev.Lines[:min(5, len(ev.Lines))] {
					facts = append(facts, phoneaside.Fact{Ref: ref, Text: line})
				}
			}
			for _, e := range slices.Backward(row.Context) {
				if e.Author != "engine" && !e.Unrecorded && e.At.Compare(row.At) <= 0 {
					facts = append(facts, phoneaside.Fact{Ref: phonefeed.Ref{Kind: "entry", ID: e.ID}, Text: e.Text})
				}
				if len(facts) >= 10 {
					break
				}
			}
			return phoneaside.Capture(a, ref, row.Ask.Title, facts), nil
		}
	}
	return phoneaside.Evidence{}, phoneaside.ErrMissing
}

func (r *Runner) phoneAsideRead(c Client, listing directory.Listing, req clientproto.LiveRequest) (any, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	var p phoneaside.Ask
	if req.Method == "phone.evidence" {
		if strictJSON(req.Params, &p.Anchor) != nil {
			return nil, "bad_call"
		}
	} else if strictJSON(req.Params, &p) != nil {
		return nil, "bad_call"
	}
	evidence, err := r.personalEvidence(ctx, c, listing, p.Anchor)
	if err != nil {
		return nil, asideReason(err)
	}
	if req.Method == "phone.evidence" {
		return evidence, ""
	}
	if _, drive := r.permits(c.ID); !drive {
		return nil, "type_denied"
	}
	model, _ := r.cfg.Engine.(phoneaside.Model)
	quote, err := r.asideQuotes.Issue(ctx, asideScope(c), p, evidence, r.cfg.Now(), model)
	return quote, asideReason(err)
}

func asideScope(c Client) string { return fmt.Sprintf("%s/%d", c.ID, c.Ver) }

func asideReason(err error) string {
	if err == nil {
		return ""
	}
	switch err.Error() {
	case "revision_changed", "not_found", "quote_expired", "bad_call", "model_unavailable", "price_unknown", "busy", "response_too_large":
		return err.Error()
	default:
		return "failed"
	}
}

func (r *Runner) dispatchPhoneAside(ctx context.Context, c Client, listing directory.Listing, p phoneaside.Commit) (phoneops.Result, error) {
	return r.phoneJournal().ApplyTracked(c.ID, p.Key, clientproto.MethodAside, mustJSON(p), func() (phoneops.Result, error) {
		if watch, drive := r.permits(c.ID); !watch || !drive || !r.isClientActive(c.ID) {
			return phoneops.Result{State: "refused", Reason: "method_denied"}, nil
		}
		anchor, ok := r.asideQuotes.Anchor(asideScope(c), p.Token, r.cfg.Now())
		if !ok {
			return phoneops.Result{State: "expired", Reason: "quote_expired"}, nil
		}
		kind := "aside"
		var evidenceErr error
		if strings.HasPrefix(anchor.ID, phoneLibraryAnchor) {
			if !allowsLiveRead(c, "phone.library.ask.quote") {
				return phoneops.Result{State: "refused", Reason: "method_denied"}, nil
			}
			kind = "library_answer"
			_, evidenceErr = r.phoneLibraryEvidence(anchor)
		} else {
			if !allowsLiveRead(c, "phone.evidence") {
				return phoneops.Result{State: "refused", Reason: "method_denied"}, nil
			}
			_, evidenceErr = r.personalEvidence(ctx, c, listing, anchor)
		}
		if err := evidenceErr; err != nil {
			if errors.Is(err, phoneaside.ErrStale) {
				return phoneops.Result{State: "stale", Reason: "revision_changed"}, nil
			}
			return phoneops.Result{State: "refused", Reason: asideReason(err)}, nil
		}
		model, _ := r.cfg.Engine.(phoneaside.Model)
		run, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		thread, err := r.asideQuotes.Run(run, asideScope(c), p, r.cfg.Now(), model)
		if err != nil {
			if errors.Is(err, phoneaside.ErrQuote) || err.Error() == "quote_expired" {
				return phoneops.Result{State: "expired", Reason: "quote_expired"}, nil
			}
			return phoneops.Result{State: "ambiguous", Reason: "delivery_unknown"}, nil
		}
		return phoneops.Result{Kind: kind, ID: thread.ID, State: "accepted", Aside: &thread}, nil
	})
}

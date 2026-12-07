package clientrun

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/clientproto"
)

type phoneStandingRules interface {
	Rules() ([]appwire.Rule, error)
	RevokePhoneStanding(id string, at time.Time) error
}

type phoneStandingRow struct {
	appwire.Rule
	Revision  string `json:"revision"`
	CanRevoke bool   `json:"can_revoke"`
}

func (r *Runner) phoneStanding(c Client, raw json.RawMessage) (any, string) {
	var p struct {
		After string `json:"after"`
		Limit int    `json:"limit"`
	}
	if strictJSON(raw, &p) != nil || len(p.After) > 2048 || p.Limit < 0 || p.Limit > 20 {
		return nil, "bad_call"
	}
	engine, ok := r.cfg.Engine.(phoneStandingRules)
	if !ok {
		return nil, "unavailable"
	}
	rules, err := engine.Rules()
	if err != nil {
		return nil, "failed"
	}
	_, drive := r.permits(c.ID)
	canRevoke := drive && slices.Contains(c.Methods, clientproto.MethodWork)
	rows := []phoneStandingRow{}
	for _, rule := range rules {
		// A manually edited rule has no saved answer to revoke.
		if rule.Action == "allow" && rule.AnsweredAt != nil && len(rule.ID) <= 2048 {
			rows = append(rows, phoneStandingRow{Rule: rule, Revision: rule.AnsweredAt.UTC().Format(time.RFC3339Nano), CanRevoke: canRevoke})
		}
	}
	if p.Limit == 0 {
		p.Limit = 12
	}
	return pageWork(rows, func(row phoneStandingRow) string { return row.ID }, func(phoneStandingRow) string { return "" }, p.After, p.Limit), ""
}

func (r *Runner) revokePhoneStanding(c Client, p phoneWorkWrite) (string, string) {
	if !slices.Contains(c.Reads, clientproto.ReadStanding) || p.Action != "revoke" {
		return "", "method_denied"
	}
	at, err := time.Parse(time.RFC3339Nano, p.Revision)
	if p.ID == "" || len(p.ID) > 2048 || err != nil || p.Chat != "" || p.Member != "" ||
		p.Text != "" || p.Title != "" || p.Repo != "" || p.Version != 0 || p.On {
		return "", "bad_call"
	}
	engine, ok := r.cfg.Engine.(phoneStandingRules)
	if !ok {
		return "", "unavailable"
	}
	if err := engine.RevokePhoneStanding(p.ID, at); err != nil {
		var wire *appwire.Error
		if errors.As(err, &wire) && wire.Code == appwire.CodeConflict {
			return "", "stale"
		}
		return "", "action_refused"
	}
	return p.ID, ""
}

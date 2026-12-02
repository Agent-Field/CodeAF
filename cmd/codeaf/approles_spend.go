package main

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
)

// roleStartLedger records which role each roles.start chat came from: the
// spend ledger names the chat, never the role.
const roleStartLedger = "role-starts.jsonl"

type roleStartRecord struct {
	Role  string    `json:"role"`
	Agent string    `json:"agent"`
	At    time.Time `json:"at"`
}

func (b *appBackend) roleStartPath() string {
	return config.ProfilePath(b.profileDir, roleStartLedger)
}

func (b *appBackend) noteRoleStart(role, agent string) {
	if role == "" || agent == "" {
		return
	}
	_ = appendJSONLine(b.roleStartPath(), roleStartRecord{Role: role, Agent: agent, At: time.Now().UTC()})
}

// roleChats is every chat roles.start made from the role.
func (b *appBackend) roleChats(role string) (map[string]bool, error) {
	out := map[string]bool{}
	err := readJSONLines(b.roleStartPath(), func(r roleStartRecord) {
		if r.Role == role && r.Agent != "" {
			out[r.Agent] = true
		}
	})
	return out, err
}

// RoleSpend adds up this month's ledger for the role's chats.
func (b *appBackend) RoleSpend(id string) (appwire.RoleSpend, error) {
	now := time.Now().In(appLedgerZone())
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	out := appwire.RoleSpend{Role: id, From: first.Format(time.DateOnly), To: now.Format(time.DateOnly)}
	if role := b.roleNamed(id); role != nil && role.ID == id {
		out.BudgetUSD = role.BudgetUSD
	}
	chats, err := b.roleChats(id)
	if err != nil {
		return out, appEngineError(err)
	}
	out.Chats = len(chats)
	if len(chats) == 0 {
		return out, nil
	}
	report, err := b.SpendReport(appwire.SpendReportAsk{Filter: appwire.SpendLedgerFilter{From: out.From, To: out.To}})
	if err != nil {
		return out, err
	}
	addRoleCells(&out, report.Cells, chats)
	return out, nil
}

// addRoleCells sums the cells whose agent is one of chats.
func addRoleCells(out *appwire.RoleSpend, cells []appwire.SpendReportCell, chats map[string]bool) {
	for _, c := range cells {
		if !chats[c.Agent] {
			continue
		}
		out.Calls += c.Calls
		out.TokensIn += c.TokensIn
		out.TokensOut += c.TokensOut
		out.UnpricedRecords += c.UnpricedRecords
		if c.CostUSD != nil {
			sum := *c.CostUSD
			if out.CostUSD != nil {
				sum += *out.CostUSD
			}
			out.CostUSD = &sum
		}
	}
}

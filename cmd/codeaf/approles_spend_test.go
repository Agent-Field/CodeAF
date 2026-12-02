package main

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

func TestARoleSpendsWhatItsChatsSpent(t *testing.T) {
	b := &appBackend{profileDir: t.TempDir()}
	b.noteRoleStart("reviewer", "a1")
	b.noteRoleStart("reviewer", "a2")
	b.noteRoleStart("writer", "a3")
	chats, err := b.roleChats("reviewer")
	if err != nil || len(chats) != 2 || !chats["a1"] || !chats["a2"] {
		t.Fatalf("chats: %v %v", chats, err)
	}
	usd := func(v float64) *float64 { return &v }
	var out appwire.RoleSpend
	addRoleCells(&out, []appwire.SpendReportCell{
		{Agent: "a1", Calls: 2, TokensIn: 100, TokensOut: 10, CostUSD: usd(1.5)},
		{Agent: "a2", Calls: 1, TokensIn: 50, TokensOut: 5, UnpricedRecords: 1},
		{Agent: "a3", Calls: 9, CostUSD: usd(9)},
	}, chats)
	if out.Calls != 3 || out.TokensIn != 150 || out.TokensOut != 15 || out.CostUSD == nil || *out.CostUSD != 1.5 || out.UnpricedRecords != 1 {
		t.Fatalf("spend: %+v", out)
	}
}

package main

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/session"
)

var _ appwire.RoleSpender = (*appBackend)(nil)

// appRoleChatsKept bounds the chats recorded per role.
const appRoleChatsKept = 1000

// recordRoleChat notes that roles.start made chat from role.
func (b *appBackend) recordRoleChat(role, chat string) {
	_ = b.crewLayer().write(func(f *appCrewLayerFile) error {
		if f.RoleChats == nil {
			f.RoleChats = map[string][]string{}
		}
		chats := append(f.RoleChats[role], chat)
		if len(chats) > appRoleChatsKept {
			chats = chats[len(chats)-appRoleChatsKept:]
		}
		f.RoleChats[role] = chats
		return nil
	})
}

// RoleSpend adds the ledger up over the role's chats and crew copies.
func (b *appBackend) RoleSpend(p appwire.RoleSpendParams) (appwire.RoleSpend, error) {
	query, err := appLedgerQuery(appwire.SpendLedgerFilter{From: p.From, To: p.To})
	if err != nil {
		return appwire.RoleSpend{}, appLedgerError(err)
	}
	found := false
	chats := map[string]bool{}
	started := 0
	if err := b.crewLayer().read(func(f *appCrewLayerFile) {
		_, found = f.Roles[p.ID]
		for _, c := range f.RoleChats[p.ID] {
			chats[c] = true
		}
		started = len(f.RoleChats[p.ID])
		for key, m := range f.Members {
			if m != nil && m.Role == p.ID {
				_, agent, _ := strings.Cut(key, "/")
				chats[agent] = true
			}
		}
	}); err != nil {
		return appwire.RoleSpend{}, appEngineError(err)
	}
	if !found {
		return appwire.RoleSpend{}, appwire.Errorf(appwire.CodeNotFound, "there is no role %s", p.ID)
	}
	out, err := roleSpendOver(query, chats)
	if err != nil {
		return appwire.RoleSpend{}, appLedgerError(err)
	}
	out.ID, out.From, out.To, out.ChatsStarted = p.ID, p.From, p.To, started
	return out, nil
}

// roleSpendOver adds up the ledger rows in query whose conversation (a task
// row's root) is one of chats.
func roleSpendOver(query session.UsageQuery, chats map[string]bool) (appwire.RoleSpend, error) {
	var out appwire.RoleSpend
	spent := map[string]bool{}
	var usd float64
	priced := false
	_, _, err := session.EachUsageLedgerEntry(appLedgerPath(), query, session.DefaultUsageLedgerBudget, func(e session.UsageEntry) error {
		chat := ""
		switch e.Kind {
		case session.SubjectConversation:
			chat = e.Subject
		case session.SubjectTask:
			chat = e.Root
		}
		if chat == "" || !chats[chat] {
			return nil
		}
		spent[chat] = true
		out.Records += e.Records
		out.Calls += e.Calls
		out.TokensIn += e.Input
		out.TokensOut += e.Output
		out.UnpricedRecords += e.Unpriced
		if e.Priced() {
			usd += e.USD
			priced = true
		}
		return nil
	})
	if err != nil {
		return appwire.RoleSpend{}, err
	}
	out.Chats = len(spent)
	if priced {
		out.CostUSD = &usd
	}
	return out, nil
}

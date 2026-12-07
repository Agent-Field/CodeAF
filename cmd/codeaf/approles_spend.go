package main

import (
	"slices"
	"strings"
	"time"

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
	var budget *float64
	if err := b.crewLayer().read(func(f *appCrewLayerFile) {
		var role *appwire.Role
		role, found = f.Roles[p.ID]
		if role != nil && role.BudgetUSD != nil {
			usd := *role.BudgetUSD
			budget = &usd
		}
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
	out.BudgetUSD = budget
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

// roleDayBudget is the role a chat belongs to (started from it, or a crew
// copy of it) and that role's day budget; "" and 0 when it has none.
func (b *appBackend) roleDayBudget(chat string) (role string, usd float64, chats map[string]bool) {
	_ = b.crewLayer().read(func(f *appCrewLayerFile) {
		for id, list := range f.RoleChats {
			if slices.Contains(list, chat) {
				role = id
				break
			}
		}
		if role == "" {
			for key, m := range f.Members {
				if _, agent, _ := strings.Cut(key, "/"); m != nil && agent == chat {
					role = m.Role
					break
				}
			}
		}
		r := f.Roles[role]
		if r == nil || r.DayBudgetUSD == nil {
			role = ""
			return
		}
		usd = *r.DayBudgetUSD
		chats = map[string]bool{}
		for _, c := range f.RoleChats[role] {
			chats[c] = true
		}
		for key, m := range f.Members {
			if m != nil && m.Role == role {
				_, agent, _ := strings.Cut(key, "/")
				chats[agent] = true
			}
		}
	})
	return role, usd, chats
}

// roleSpentToday is what chats spent on now's local day.
func roleSpentToday(chats map[string]bool, now time.Time) (float64, error) {
	day := now.In(appLedgerZone()).Format(time.DateOnly)
	query, err := appLedgerQuery(appwire.SpendLedgerFilter{From: day, To: day})
	if err != nil {
		return 0, err
	}
	out, err := roleSpendOver(query, chats)
	if err != nil || out.CostUSD == nil {
		return 0, err
	}
	return *out.CostUSD, nil
}

// roleDayRefused is a turn the role's day budget would not let start,
// answered like the day cap's: it fails before it begins and its words wait.
func (b *appBackend) roleDayRefused(a *appAgent, live *appLive, text, clientID string, spent, limit float64) uint64 {
	turn := b.turns.Add(1)
	words := "Role day budget reached · " + appUSD(spent) + " of " + appUSD(limit)
	var id string
	b.locked(func() {
		id = a.view.ID
		a.failed, a.failedKind, a.failedClient = text, appwire.ErrorBudget, clientID
		a.view.Retryable = text != ""
	})
	live.box.Event(appwire.EventTurnStarted, appwire.TurnStarted{Agent: id, Turn: turn})
	live.box.Event(appwire.EventTurnDone, appwire.TurnDone{Agent: id, Turn: turn, ClientID: clientID, OK: false, Error: words, ErrorKind: appwire.ErrorBudget})
	return turn
}

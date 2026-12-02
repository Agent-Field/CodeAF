package main

import (
	"context"
	"slices"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// conversationShareLedger is the local record of every copy this computer
// shared: the server's share does not say which local conversation it was
// made from, so crews.people reads it here.
const conversationShareLedger = "conversation-shares.jsonl"

type localShareRecord struct {
	Agent      string    `json:"agent"`
	Connection string    `json:"connection"`
	Share      string    `json:"share"`
	Recipient  string    `json:"recipient"`
	At         time.Time `json:"at"`
}

func (b *appBackend) shareLedgerPath() string {
	return config.ProfilePath(b.profileDir, conversationShareLedger)
}

// noteLocalShare appends one share; a failure to note it never undoes the
// share, which the server already holds.
func (b *appBackend) noteLocalShare(connection, agent string, s api.ConversationShare) {
	if s.ID == "" {
		return
	}
	at := s.CreatedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	_ = appendJSONLine(b.shareLedgerPath(), localShareRecord{Agent: agent, Connection: connection, Share: s.ID, Recipient: s.Recipient, At: at.UTC()})
}

func (b *appBackend) localShares() ([]localShareRecord, error) {
	var out []localShareRecord
	err := readJSONLines(b.shareLedgerPath(), func(r localShareRecord) {
		if r.Share != "" {
			out = append(out, r)
		}
	})
	return out, err
}

// CrewPeople is the owner, then each copy shared from one of the crew's
// conversations, present or former, newest first.
func (b *appBackend) CrewPeople(id string) (appwire.CrewPeople, error) {
	crew, err := b.CrewGet(id)
	if err != nil {
		return appwire.CrewPeople{}, err
	}
	agents := map[string]bool{}
	for _, m := range append(slices.Clone(crew.Members), crew.FormerMembers...) {
		agents[m.Agent] = true
	}
	shares, err := b.localShares()
	if err != nil {
		return appwire.CrewPeople{}, appEngineError(err)
	}
	out := appwire.CrewPeople{People: []appwire.CrewPerson{{You: true}}}
	seen := map[string]bool{}
	for i := len(shares) - 1; i >= 0; i-- {
		s := shares[i]
		if !agents[s.Agent] || seen[s.Share] {
			continue
		}
		seen[s.Share] = true
		at := s.At
		out.People = append(out.People, appwire.CrewPerson{Handle: s.Recipient, Agent: s.Agent, Connection: s.Connection, Share: s.Share, At: &at})
	}
	return out, nil
}

// CrewShare sends a copy of each of the crew's present conversations to one
// person, stopping at the first refusal (the shares made before it stand).
func (b *appBackend) CrewShare(connection, id, recipient string) (appwire.CrewShared, error) {
	crew, err := b.CrewGet(id)
	if err != nil {
		return appwire.CrewShared{}, err
	}
	if len(crew.Members) == 0 {
		return appwire.CrewShared{}, appwire.Errorf(appwire.CodeBadParams, "the crew has no conversations to share")
	}
	out := appwire.CrewShared{Shares: []api.ConversationShare{}}
	for _, m := range crew.Members {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		s, err := b.OrgLocalConversationShare(ctx, connection, m.Agent, recipient)
		cancel()
		if err != nil {
			return out, err
		}
		out.Shares = append(out.Shares, s)
	}
	return out, nil
}

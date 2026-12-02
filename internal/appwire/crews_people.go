package appwire

import (
	"encoding/json"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureCrewsPeople: crews.people answers who can see a crew, and
// crews.share sends a copy of each of its conversations to one person of an
// organization. A crew lives on this computer: only its owner sees it live,
// and a person it is shared with reads a copy, as
// factory.org_local_conversation_share makes.
const FeatureCrewsPeople = "crews.people"

// CrewPerson is one person who can see a crew. You is the owner on this
// computer; every other row is a copy shared from one of the crew's
// conversations.
type CrewPerson struct {
	You        bool       `json:"you,omitempty"`
	Handle     string     `json:"handle,omitempty"`
	Agent      string     `json:"agent,omitempty"`
	Connection string     `json:"connection,omitempty"`
	Share      string     `json:"share,omitempty"`
	At         *time.Time `json:"at,omitempty"`
}

// CrewPeople is crews.people: the owner first, then shared copies, newest
// first.
type CrewPeople struct {
	People []CrewPerson `json:"people"`
}

// CrewShareParams shares a crew's conversations, as copies, with one person.
type CrewShareParams struct {
	OrgConn
	ID        string `json:"id"`
	Recipient string `json:"recipient"`
}

// CrewShared is what crews.share made: one share per conversation.
type CrewShared struct {
	Shares []api.ConversationShare `json:"shares"`
}

// CrewPeopleReader serves crews.people and crews.share.
type CrewPeopleReader interface {
	CrewPeople(id string) (CrewPeople, error)
	CrewShare(connection, id, recipient string) (CrewShared, error)
}

func init() {
	methods["crews.people"] = shaped[crewID, CrewPeople](func(e Engine, raw json.RawMessage) (*CrewPeople, error) {
		r, ok := e.(CrewPeopleReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve crews.people")
		}
		var p crewID
		if err := decodeStrict("crews.people", raw, &p); err != nil {
			return nil, err
		}
		if err := needID("crews.people", p.ID); err != nil {
			return nil, err
		}
		out, err := r.CrewPeople(p.ID)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
	methods["crews.share"] = shaped[CrewShareParams, CrewShared](func(e Engine, raw json.RawMessage) (*CrewShared, error) {
		r, ok := e.(CrewPeopleReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve crews.share")
		}
		var p CrewShareParams
		if err := decodeStrict("crews.share", raw, &p); err != nil {
			return nil, err
		}
		if err := needID("crews.share", p.ID); err != nil {
			return nil, err
		}
		connection, err := p.id()
		if err != nil {
			return nil, err
		}
		recipient, err := orgHandle(p.Recipient)
		if err != nil {
			return nil, err
		}
		out, err := r.CrewShare(connection, p.ID, recipient)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

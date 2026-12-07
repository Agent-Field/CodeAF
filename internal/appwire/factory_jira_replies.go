package appwire

import (
	"context"
	"strings"
)

// ── factory.jira_replies_set: WHAT THE FACTORY WRITES BACK ON A TICKET ──────
//
// A connected factory comments on the ticket a job came from at three
// moments: when the job opens its pull request (the link), when that pull
// request merges, and when the job stops for a person (its own words). Each
// is its own setting, all on for a new connection, and factory.jira_status
// says them as replies. factory.jira_replies_set PARAMS ARE {factory,
// pr_opened, merged, needs_person}, every one required, so a caller that
// meant to change one cannot turn the others off by leaving them out.
//
// The setting is the connection's: whoever may connect the factory on this
// machine may set it, connecting again keeps it, and disconnecting forgets it
// with the rest. A moment turned off writes nothing on the ticket; it never
// changes what the job does. Moving a ticket's status and refusal comments
// are not written back by the factory at all.

// FeatureFactoryJiraReplies is announced in hello when factory.jira_status
// carries replies and the engine serves factory.jira_replies_set.
const FeatureFactoryJiraReplies = "factory.jira_replies"

// FactoryJiraReplies is which moments the factory writes back on a ticket.
type FactoryJiraReplies struct {
	PROpened    bool `json:"pr_opened"`
	Merged      bool `json:"merged"`
	NeedsPerson bool `json:"needs_person"`
}

// FactoryJiraRepliesSetParams is one change of every moment at once.
type FactoryJiraRepliesSetParams struct {
	Factory     string `json:"factory"`
	PROpened    *bool  `json:"pr_opened"`
	Merged      *bool  `json:"merged"`
	NeedsPerson *bool  `json:"needs_person"`
}

// FactoryJiraReplier is the engine's half of factory.jira_replies_set.
type FactoryJiraReplier interface {
	FactoryJiraRepliesSet(ctx context.Context, id string, r FactoryJiraReplies) (FactoryJiraStatus, error)
}

func init() {
	const name = "factory.jira_replies_set"
	methods[name] = typed(func(e Engine, p FactoryJiraRepliesSetParams) (*FactoryJiraStatus, error) {
		j, ok := e.(FactoryJiraReplier)
		if _, isJira := e.(FactoryJira); !ok || !isJira {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		if p.PROpened == nil || p.Merged == nil || p.NeedsPerson == nil {
			return nil, Errorf(CodeBadParams, "pr_opened, merged and needs_person are all required")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := j.FactoryJiraRepliesSet(ctx, id, FactoryJiraReplies{PROpened: *p.PROpened, Merged: *p.Merged, NeedsPerson: *p.NeedsPerson})
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

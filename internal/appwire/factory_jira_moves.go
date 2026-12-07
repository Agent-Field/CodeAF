package appwire

import (
	"context"
	"strings"
)

// ── factory.jira_moves_set: MOVING A TICKET ON AN OUTCOME ───────────────────
//
// A connected factory may also move the ticket a job came from to a status at
// the same three moments it comments at: when the job opens its pull request,
// when that merges, and when the job stops for a person. Each moment names
// its own status, "" for none, and EVERY CONNECTION STARTS WITH NONE: moving
// tickets is off until a person names a status. A ticket moves only through a
// transition Jira offers the connected credential on that ticket as it
// stands; a status Jira does not offer moves nothing. factory.jira_status
// carries moves while connected. factory.jira_moves_set PARAMS ARE
// {factory, pr_opened, merged, needs_person}, every one required ("" for
// none), so a caller that meant to change one cannot clear the others.
// The setting is the connection's, kept and forgotten as replies are.

// FeatureFactoryJiraMoves is announced in hello when factory.jira_status
// carries moves and the engine serves factory.jira_moves_set.
const FeatureFactoryJiraMoves = "factory.jira_moves"

// FactoryJiraMoves is the status each moment moves a ticket to; "" moves
// nothing.
type FactoryJiraMoves struct {
	PROpened    string `json:"pr_opened"`
	Merged      string `json:"merged"`
	NeedsPerson string `json:"needs_person"`
}

// FactoryJiraMovesSetParams is one change of every moment at once.
type FactoryJiraMovesSetParams struct {
	Factory     string  `json:"factory"`
	PROpened    *string `json:"pr_opened"`
	Merged      *string `json:"merged"`
	NeedsPerson *string `json:"needs_person"`
}

// FactoryJiraMover is the engine's half of factory.jira_moves_set.
type FactoryJiraMover interface {
	FactoryJiraMovesSet(ctx context.Context, id string, m FactoryJiraMoves) (FactoryJiraStatus, error)
}

// maxJiraStatus is the longest status name, in bytes, as the factory keeps it.
const maxJiraStatus = 255

func withFactoryJiraMovesFeature(hello Hello, e Engine) Hello {
	if _, ok := e.(Factory); !ok {
		return hello
	}
	if _, ok := e.(FactoryJiraMover); ok {
		hello = withFeature(hello, FeatureFactoryJiraMoves)
	}
	return hello
}

func init() {
	const name = "factory.jira_moves_set"
	methods[name] = typed(func(e Engine, p FactoryJiraMovesSetParams) (*FactoryJiraStatus, error) {
		j, ok := e.(FactoryJiraMover)
		if _, isJira := e.(FactoryJira); !ok || !isJira {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", name)
		}
		id, err := factoryID(strings.TrimSpace(p.Factory))
		if err != nil {
			return nil, err
		}
		if p.PROpened == nil || p.Merged == nil || p.NeedsPerson == nil {
			return nil, Errorf(CodeBadParams, "pr_opened, merged and needs_person are all required; send an empty status for none")
		}
		m := FactoryJiraMoves{PROpened: strings.TrimSpace(*p.PROpened), Merged: strings.TrimSpace(*p.Merged), NeedsPerson: strings.TrimSpace(*p.NeedsPerson)}
		for _, s := range []string{m.PROpened, m.Merged, m.NeedsPerson} {
			if len(s) > maxJiraStatus || strings.ContainsAny(s, "\r\n") {
				return nil, Errorf(CodeBadParams, "a status is one line of at most 255 bytes")
			}
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := j.FactoryJiraMovesSet(ctx, id, m)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

package appwire

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/searchtext"
)

// FeatureOrgMentionCandidates exposes the visible organization directory to the mention picker.
const FeatureOrgMentionCandidates = "org.people.mention_candidates"

type orgMentionCandidatesParams struct {
	OrgConn
	Query     string `json:"query,omitempty"`
	Recipient string `json:"recipient,omitempty"`
}

type directoryCandidate struct {
	Handle string `json:"handle"`
	Name   string `json:"name,omitempty"`
	// Evidence is the factory's collaboration evidence between the caller
	// and this person (org.teams.teammates only, FeatureOrgTeamCollaboration);
	// absent when it counted none or could not say.
	Evidence *orgCollaborationEvidence `json:"evidence,omitempty"`
}

type orgCollaborationEvidence struct {
	SharedThreads int       `json:"shared_threads"`
	SharedTickets int       `json:"shared_tickets"`
	LastAt        time.Time `json:"last_at"`
}

type directoryCandidates struct {
	People    []directoryCandidate `json:"people"`
	Truncated bool                 `json:"truncated,omitempty"`
}

func init() {
	methods[FeatureOrgMentionCandidates] = typed(func(e Engine, p orgMentionCandidatesParams) (result *directoryCandidates, err error) {
		o, err := factoryOrgOf(e, FeatureOrgMentionCandidates)
		if err != nil {
			return nil, err
		}
		conn, err := p.id()
		if err != nil {
			return nil, err
		}
		query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(p.Query), "@"))
		if len(query) > 256 || !noControl(query) {
			return nil, Errorf(CodeBadParams, "enter a person name or handle")
		}
		var recipient string
		if p.Recipient != "" {
			handle, err := orgHandle(p.Recipient)
			if err != nil {
				return nil, err
			}
			recipient = factory.NormalizeHandle(handle)
		}
		ctx, cancel := factoryCall()
		defer cancel()
		ctx, check, err := orgSearchScope(ctx, o, conn)
		if err != nil {
			return nil, err
		}
		defer checkOrgSearchReply(&result, &err, check)
		return readDirectoryCandidates(ctx, o, conn, query, recipient, "", nil)
	})
}

func readDirectoryCandidates(ctx context.Context, o FactoryOrg, conn, query, recipient, excludedTeam string, excludedHandles []string) (*directoryCandidates, error) {
	path := "/v1/people"
	params := url.Values{}
	if query != "" {
		params.Set("query", query)
	}
	if recipient != "" {
		params.Set("recipient", recipient)
	}
	if excludedTeam != "" {
		params.Set("exclude_team", excludedTeam)
	}
	if len(params) != 0 {
		path += "?" + params.Encode()
	}
	var directory api.People
	if err := searchRefRead(ctx, o, conn, path, false, &directory); err != nil {
		return nil, err
	}
	excluded := make(map[string]bool, len(excludedHandles))
	for _, handle := range excludedHandles {
		excluded[handle] = true
	}
	out := &directoryCandidates{People: []directoryCandidate{}}
	for _, person := range directory.People {
		if person.You || person.Role != "member" || person.Handle == "" || excluded[person.Handle] || recipient != "" && person.Handle != recipient {
			continue
		}
		if query != "" && searchtext.Relevance(person.Handle, query) == 3 && searchtext.Relevance(person.Name, query) == 3 {
			continue
		}
		out.People = append(out.People, directoryCandidate{Handle: person.Handle, Name: person.Name})
	}
	slices.SortStableFunc(out.People, func(a, b directoryCandidate) int {
		if query == "" {
			return cmp.Compare(a.Handle, b.Handle)
		}
		rank := func(p directoryCandidate) int {
			return min(searchtext.Relevance(p.Handle, query), searchtext.Relevance(p.Name, query))
		}
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Handle, b.Handle))
	})
	out.Truncated = directory.Truncated || len(out.People) > 50
	out.People = out.People[:min(50, len(out.People))]
	return out, nil
}

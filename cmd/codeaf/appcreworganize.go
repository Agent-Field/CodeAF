package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/config"
	"github.com/Agent-Field/codeaf/internal/provider"
	"github.com/Agent-Field/codeaf/internal/roles"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

var _ appwire.CrewsOrganizer = (*appBackend)(nil)

// CrewsOrganize reads the open crews as stored, never the repairing teams
// loader or watch.
// Naming uses a conversation's existing door, including hosted Teams.Propose;
// no turn, manager or team is created to obtain a suggestion.
func (b *appBackend) CrewsOrganize(ctx context.Context, ask appwire.OrganizeAsk) (*appwire.OrganizeReply, error) {
	if err := appwire.CheckOrganizeAsk(ask); err != nil {
		return nil, err
	}
	// Only open crews are organized into, or counted as quiet: closed ones are
	// not read.
	file, err := teamstore.LoadOpen(b.crewProfile())
	if err != nil {
		return nil, appEngineError(overviewReadError(err, ""))
	}
	agents, err := b.ListAgents("")
	if err != nil {
		return nil, appEngineError(err)
	}
	// Equal timestamps occur when several conversations arrive in one batch.
	// Their order must be stable between the estimate and approval.
	sort.Slice(agents, func(i, j int) bool {
		if agents[i].UpdatedAt.Equal(agents[j].UpdatedAt) {
			return agents[i].ID < agents[j].ID
		}
		return agents[i].UpdatedAt.After(agents[j].UpdatedAt)
	})
	convs, teams := appOrganizeInputs(agents, file.Teams)
	out := &appwire.OrganizeReply{New: []appwire.OrganizeNew{}, Additions: []appwire.OrganizeAddition{}}
	if ask.Pass == "folders" {
		return b.organizeFolders(ctx, out, file, convs, teams)
	}
	proposer := b.organizeProposer
	if proposer == nil {
		loose := session.OrganizeUnassigned(convs, teams)
		if len(loose) == 0 {
			return out, ctx.Err()
		}
		var endRead func()
		proposer, endRead, err = b.organizeNamingDoor(loose[0])
		if err != nil {
			return nil, appOrganizeError(err)
		}
		defer endRead()
	}
	priced := &appPricedOrganize{app: b, proposer: proposer, approval: ask.Approval}
	rows, res, err := session.OrganizeModel(ctx, priced, convs, teams)
	if err != nil {
		return nil, appOrganizeError(err)
	}
	out.Estimate, out.CostUSD, out.Model = priced.estimate, res.CostUSD, res.Model
	for _, p := range rows {
		if p.Team == "" {
			out.New = append(out.New, appwire.OrganizeNew{Name: p.Name, Agents: p.Keys, Why: p.Reason})
		} else {
			out.Additions = append(out.Additions, appwire.OrganizeAddition{Crew: p.Team, Agents: p.Keys, Why: p.Reason})
		}
	}
	return out, ctx.Err()
}

type appOrganizeQuote struct {
	estimate appwire.OrganizeEstimate
	input    [32]byte
}

type appPricedOrganize struct {
	app      *appBackend
	proposer session.TeamProposer
	approval string
	estimate *appwire.OrganizeEstimate
}

func (p *appPricedOrganize) ProposeTeams(ctx context.Context, in session.TeamProposalInput) (session.TeamProposal, error) {
	if p.proposer == nil {
		return session.TeamProposal{}, session.ErrNoNamingModel
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return session.TeamProposal{}, err
	}
	digest := sha256.Sum256(raw)
	in.Priced = true
	if p.approval != "" {
		p.app.locked(func() {
			if quote := p.app.organizeQuote; quote != nil && quote.estimate.Approval == p.approval &&
				p.app.now().Before(quote.estimate.ExpiresAt) && quote.input == digest {
				in.QuoteID = quote.estimate.Approval
				in.ApprovedPrice = &session.TeamProposalPrice{Model: quote.estimate.Model, USD: quote.estimate.USD}
				p.app.organizeQuote = nil
			}
		})
		if in.ApprovedPrice == nil {
			return session.TeamProposal{}, appwire.Errorf(appwire.CodeConflict, "this Organize estimate is no longer current; get a new one")
		}
		return p.proposer.ProposeTeams(ctx, in)
	}
	quoted, err := p.proposer.ProposeTeams(ctx, in)
	if err != nil {
		return session.TeamProposal{}, err
	}
	price := quoted.Price
	if price == nil || price.Model == "" || price.USD < 0 || math.IsNaN(price.USD) || math.IsInf(price.USD, 0) {
		return session.TeamProposal{}, errors.New("the naming engine did not return a price")
	}
	estimate := appwire.OrganizeEstimate{
		Approval: rand.Text(), Model: price.Model, USD: price.USD, ExpiresAt: p.app.now().UTC().Add(2 * time.Minute),
	}
	p.app.locked(func() { p.app.organizeQuote = &appOrganizeQuote{estimate: estimate, input: digest} })
	p.estimate = &estimate
	return session.TeamProposal{}, nil
}

// appOrganizeError preserves the missing-role refusal across a hosted call,
// whose existing error envelope carries a sentence rather than a Go sentinel.
func appOrganizeError(err error) error {
	var overrun *provider.QuoteOverrun
	if errors.As(err, &overrun) {
		return &appwire.Error{Code: "quote_overrun", Message: provider.ErrQuoteOverrun.Error(), Detail: overrun}
	}
	if errors.Is(err, provider.ErrQuotePrompt) || errors.Is(err, provider.ErrQuoteUnconfirmed) {
		return appwire.Errorf(appwire.CodeConflict, "%s", err)
	}

	if errors.Is(err, session.ErrNoNamingModel) || strings.Contains(err.Error(), session.ErrNoNamingModel.Error()) {
		return appwire.Errorf(appwire.CodeNoNamingModel, "no naming model is set")
	}
	return appEngineError(err)
}

// appOrganizeInputs adapts agent ids on a private copy of stored memberships.
func appOrganizeInputs(agents []appwire.Agent, stored []teamstore.Team) ([]session.OrganizeConversation, []teamstore.Team) {
	var convs []session.OrganizeConversation
	for _, a := range agents {
		if a.State == appwire.StateArchived || a.State == appwire.StateClosed {
			continue
		}
		convs = append(convs, session.OrganizeConversation{Key: a.ID, Title: a.Title, Folder: a.Workspace})
	}
	// The store speaks transcript keys; the app speaks opaque agent ids. Translate
	// a private copy so neither the snapshot nor the persisted memberships change.
	teams := append([]teamstore.Team(nil), stored...)
	for i := range teams {
		teams[i].Members = append([]teamstore.Member(nil), teams[i].Members...)
		for j, m := range teams[i].Members {
			teams[i].Members[j].Key = appMemberAgent(m)
		}
	}
	return convs, teams
}

// organizeFolders answers the free pass, using the store's quiet detector.
func (b *appBackend) organizeFolders(ctx context.Context, out *appwire.OrganizeReply, file *teamstore.File, convs []session.OrganizeConversation, teams []teamstore.Team) (*appwire.OrganizeReply, error) {
	loose, open := len(session.OrganizeUnassigned(convs, teams)), 0
	for _, t := range teams {
		if !t.Root && !t.Closed() {
			open++
		}
	}
	out.AgentsUnassigned, out.CrewsOpen = &loose, &open
	quiet, err := teamstore.QuietDetails(b.crewProfile(), file, b.now(), teamstore.QuietAfter)
	if err != nil {
		return nil, appEngineError(err)
	}
	if quiet == nil {
		quiet = []teamstore.QuietCrew{}
	}
	out.Quiet = &quiet
	for _, p := range session.OrganizeUnassignedFolders(convs, teams) {
		out.New = append(out.New, appwire.OrganizeNew{Name: p.Name, Folder: p.Folder, Agents: p.Keys, Why: "from the folder"})
	}
	return out, ctx.Err()
}

// organizeNamingDoor discovers ownership before interpreting the local profile.
// Joining an existing engine never boots a conversation merely to name teams.
func (b *appBackend) organizeNamingDoor(c session.OrganizeConversation) (session.TeamProposer, func(), error) {
	a, live, endRead, err := b.borrowExisting(c.Key)
	if err != nil {
		return nil, nil, err
	}
	if live != nil {
		proposer, _ := live.conn.Conv.(session.TeamProposer)
		return proposer, endRead, nil
	}
	endRead()
	conn, err := appJoinExisting(appOpenAsk{Workspace: c.Folder, Transcript: a.transcript}, nil)
	if err != nil {
		return nil, nil, err
	}
	if conn != nil {
		proposer, _ := conn.Conv.(session.TeamProposer)
		return proposer, conn.Release, nil
	}
	source, err := v3RolesSource(c.Folder, b.crewProfile())
	if err != nil {
		return nil, nil, err
	}
	// The floor is the model the person chose: naming is background work and
	// nothing ships a model for it (internal/roles/background.go).
	resolved, err := roles.Resolve(source, roles.RoleTitle, config.ChosenModelAt(b.crewProfile()))
	if err != nil {
		return nil, nil, session.ErrNoNamingModel
	}
	proc, err := openAppEngineProcess()
	if err != nil {
		return nil, nil, err
	}
	settings := proc.Settings
	proposer, err := session.NewTeamProposer(session.TeamProposerConfig{Model: resolved, APIKey: settings.APIKey, BaseURL: settings.BaseURL, Sources: settings.Sources, ProfileDir: settings.ProfileDir, RolesSource: source})
	return proposer, func() {}, err
}

package appwire

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/session"
	teamstore "github.com/Agent-Field/codeaf/internal/teams"
)

// FeatureCrewsOrganize advertises both read-only suggestion passes.
const FeatureCrewsOrganize = "crews.organize"
const FeatureCrewsOrganizeProjectLinks = "crews.organize.project_links"
const FeatureCrewsOrganizeApply = "crews.organize.apply"

// CodeNoNamingModel lets the sheet retain its folder suggestions alone.
const CodeNoNamingModel = "no_naming_model"

// OrganizeAsk chooses the free folder pass or one naming-role request.
type OrganizeAsk struct {
	Pass string `json:"pass"`
	OrganizeFilesParams
	Scope *api.OrgOrganizeScope `json:"scope,omitempty"`
	// Approval is the quoted model request the person approved.
	Approval string `json:"approval,omitempty"`
}

// OrganizeNew is a suggested crew; Folder is present only in the folder pass.
type OrganizeNew struct {
	Name   string   `json:"name"`
	Folder string   `json:"folder,omitempty"`
	Agents []string `json:"agents"`
	Why    string   `json:"why"`
}

// OrganizeAddition adds agents to an existing crew without changing its name.
type OrganizeAddition struct {
	Crew   string   `json:"crew"`
	Agents []string `json:"agents"`
	Why    string   `json:"why"`
}

// OrganizeEstimate exposes the priced request before any model is called.
type OrganizeEstimate struct {
	Approval  string    `json:"approval"`
	Model     string    `json:"model"`
	USD       float64   `json:"usd"`
	ExpiresAt time.Time `json:"expires_at"`
}

// OrganizeReply contains suggestions only. CostUSD is absent when usage did not
// publish a price; it is never estimated from prompt size or catalogue prices.
type OrganizeReply struct {
	Plan             *api.OrgOrganizePlan      `json:"plan,omitempty"`
	FileMoves        *api.OrganizeFilesPreview `json:"file_moves,omitempty"`
	Estimate         *OrganizeEstimate         `json:"estimate,omitempty"`
	AgentsUnassigned *int                      `json:"agents_unassigned,omitempty"`
	CrewsOpen        *int                      `json:"crews_open,omitempty"`
	New              []OrganizeNew             `json:"new"`
	Additions        []OrganizeAddition        `json:"additions"`
	Quiet            *[]teamstore.QuietCrew    `json:"quiet,omitempty"`
	CostUSD          *float64                  `json:"cost_usd,omitempty"`
	Model            string                    `json:"model,omitempty"`
}

// CrewsOrganizer serves either pass without applying or saving suggestions.
type CrewsOrganizer interface {
	CrewsOrganize(context.Context, OrganizeAsk) (*OrganizeReply, error)
}

func withCrewsOrganizeFeature(h Hello, e Engine) Hello {
	if _, ok := e.(CrewsOrganizer); ok {
		return withFeature(h, FeatureCrewsOrganize)
	}
	return h
}

// CheckOrganizeAsk refuses a missing or unknown pass before reading anything.
func CheckOrganizeAsk(p OrganizeAsk) error {
	if p.Scope != nil || p.Connection != "" || p.Factory != "" {
		return Errorf(CodeBadParams, "scope and connection are only for project_links")
	}
	if p.Pass != "folders" && p.Pass != "model" {
		return Errorf(CodeBadParams, "pass is folders or model")
	}
	if p.Approval != "" && (p.Pass != "model" || len(p.Approval) > 128 || !noControl(p.Approval)) {
		return Errorf(CodeBadParams, "approval must name a model estimate")
	}
	return nil
}

func init() {
	methods[FeatureCrewsOrganize] = typed(func(e Engine, p OrganizeAsk) (*OrganizeReply, error) {
		if p.Pass == "project_links" {
			return organizeProjectLinks(e, p)
		}
		if p.Pass == "files" {
			if p.Approval != "" || p.Confirmed {
				return nil, Errorf(CodeBadParams, "use the apply call to confirm file moves")
			}
			preview, err := previewOrganizeFiles(e, p.OrganizeFilesParams)
			if err != nil {
				return nil, err
			}
			return &OrganizeReply{FileMoves: preview, New: []OrganizeNew{}, Additions: []OrganizeAddition{}}, nil
		}
		if p.Connection != "" || p.Factory != "" {
			return nil, Errorf(CodeBadParams, "an organization connection only serves the files pass")
		}
		if err := CheckOrganizeAsk(p); err != nil {
			return nil, err
		}
		door, ok := e.(CrewsOrganizer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve crews.organize")
		}
		wait := session.OrganizeWait
		if p.Pass == "folders" {
			wait = 2 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		return door.CrewsOrganize(ctx, p)
	})

	methods[FeatureCrewsOrganizeApply] = orgMethod[OrgOrganizeApplyParams, api.OrgOrganizeApplied](FeatureCrewsOrganizeApply, func(p OrgOrganizeApplyParams) (OrgRequest, error) {
		if p.Revision == nil || *p.Revision < 0 || !p.Confirmed || p.Approval == "" || len(p.Approval) > 128 || !noControl(p.Approval) {
			return OrgRequest{}, Errorf(CodeBadParams, "confirm a reviewed plan with its project revision")
		}
		return OrgRequest{Method: http.MethodPost, Path: "/v1/organize/apply", IfMatch: strconv.Itoa(*p.Revision),
			Body: map[string]any{"approval": p.Approval, "confirmed": p.Confirmed}}, nil
	})
}

type OrgOrganizeApplyParams struct {
	OrgConn
	Approval  string `json:"approval"`
	Revision  *int   `json:"revision"`
	Confirmed bool   `json:"confirmed"`
}

func organizeProjectLinks(e Engine, p OrganizeAsk) (*OrganizeReply, error) {
	if p.Scope == nil || p.Connection == "" || p.Approval != "" {
		return nil, Errorf(CodeBadParams, "project_links needs an organization and scope")
	}
	o, err := factoryOrgOf(e, FeatureCrewsOrganizeProjectLinks)
	if err != nil {
		return nil, err
	}
	connection, err := (OrgConn{Connection: p.Connection}).id()
	if err != nil {
		return nil, err
	}
	ctx, cancel := factoryCall()
	defer cancel()
	var plan api.OrgOrganizePlan
	if err := o.FactoryOrgCall(ctx, connection, OrgRequest{Method: http.MethodPost, Path: "/v1/organize/preview", Body: p.Scope}, &plan); err != nil {
		return nil, err
	}
	return &OrganizeReply{Plan: &plan, New: []OrganizeNew{}, Additions: []OrganizeAddition{}}, nil
}

package appwire

import (
	"net/http"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureCrewsOrganizeFiles = "crews.organize_files"
const methodCrewsOrganizeApply = "crews.organize_apply"

type OrganizeFilesParams struct {
	OrgConn
	Source string `json:"source"`
	api.OrganizeFiles
}

type OrganizeFilesPreview struct {
	Source         string              `json:"source"`
	To             string              `json:"to"`
	SourceRev      int                 `json:"source_rev"`
	DestinationRev int                 `json:"destination_rev"`
	Folder         string              `json:"folder"`
	USD            float64             `json:"usd"`
	Files          []OrgWorkstreamFile `json:"files"`
}

func organizeFilesRequest(p OrganizeFilesParams) (OrgRequest, error) {
	source, err := orgWorkstreamPath(p.Source)
	if err != nil {
		return OrgRequest{}, err
	}
	if _, err := orgWorkstreamPath(p.To); err != nil {
		return OrgRequest{}, err
	}
	return OrgRequest{Method: http.MethodPost, Path: source + "/files/organize", Body: p.OrganizeFiles}, nil
}

func init() {
	const resolveOutput = "crews.organize_output_get"
	methods[resolveOutput] = orgMethod[OrgFileParams, factory.FileTarget](resolveOutput, func(p OrgFileParams) (OrgRequest, error) {
		path, err := orgFilePath(p.ID, p.File)
		return OrgRequest{Method: http.MethodGet, Path: path + "/output"}, err
	})

	methods[methodCrewsOrganizeApply] = orgMethod[OrganizeFilesParams, api.OrganizeFilesResult](methodCrewsOrganizeApply, func(p OrganizeFilesParams) (OrgRequest, error) {
		if !p.Confirmed {
			return OrgRequest{}, Errorf(CodeBadParams, "confirm the proposed file moves")
		}
		return organizeFilesRequest(p)
	})
}

func previewOrganizeFiles(e Engine, p OrganizeFilesParams) (*OrganizeFilesPreview, error) {
	p.Confirmed = false
	o, err := factoryOrgOf(e, FeatureCrewsOrganizeFiles)
	if err != nil {
		return nil, err
	}
	conn, err := p.id()
	if err != nil {
		return nil, err
	}
	req, err := organizeFilesRequest(p)
	if err != nil {
		return nil, err
	}
	ctx, cancel := factoryCall()
	defer cancel()
	var out OrgWorkstreamFiles
	if err := o.FactoryOrgCall(ctx, conn, req, &out); err != nil {
		return nil, err
	}
	return &OrganizeFilesPreview{Source: p.Source, To: p.To, SourceRev: p.SourceRev, DestinationRev: p.DestinationRev, Folder: p.Folder, Files: out.Files}, nil
}

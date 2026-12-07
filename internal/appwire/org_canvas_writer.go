package appwire

import (
	"encoding/json"
	"net/http"
)

// FeatureOrgCanvasWriter names an engine that serves org.canvas.writer: for a
// canvas the caller may edit, proof of that edit right, the organization's
// Writer agent when the roster has one, and an unsent draft. Nothing is
// granted or sent.
const FeatureOrgCanvasWriter = "org.canvas.writer"

func init() {
	methods[FeatureOrgCanvasWriter] = orgMethod[OrgCanvasParams, json.RawMessage](FeatureOrgCanvasWriter, func(p OrgCanvasParams) (OrgRequest, error) {
		path, err := orgCanvasPath(p.ID)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodGet, Path: path + "/writer"}, nil
	})
}

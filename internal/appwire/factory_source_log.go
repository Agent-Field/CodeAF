package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureFactorySourceLog is both the hello word and the method:
// factory.source_log {source} answers that source's recent reads, its
// write-backs and this week's counts (Sources page F06). Operator only.
const FeatureFactorySourceLog = "factory.source_log"

type FactorySourceLogParams struct {
	OrgConn
	Source string `json:"source"`
}

func init() {
	methods[FeatureFactorySourceLog] = orgMethod[FactorySourceLogParams, api.SourceLog](FeatureFactorySourceLog, func(p FactorySourceLogParams) (OrgRequest, error) {
		name, err := orgSegment("source", p.Source)
		if err != nil {
			return OrgRequest{}, err
		}
		return OrgRequest{Method: http.MethodGet, Path: "/v1/sources/" + url.PathEscape(name) + "/log"}, nil
	})
}

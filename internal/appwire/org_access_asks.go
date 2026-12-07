package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FeatureOrgAccessAsks names an engine that serves org.access.ask,
// org.access.asks and org.access.ask_close: asking for access from a sealed
// reference without learning anything about the item.
const FeatureOrgAccessAsks = "org.access.asks"

type orgAccessAskNew struct {
	OrgConn
	api.AccessAskNew
}

type orgAccessAskClose struct {
	OrgConn
	Ask string `json:"ask"`
}

func init() {
	const ask = "org.access.ask"
	methods[ask] = orgMethod[orgAccessAskNew, api.AccessAskSent](ask, func(p orgAccessAskNew) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: "/v1/access/asks", Body: p.AccessAskNew}, nil
	})
	methods[FeatureOrgAccessAsks] = orgMethod[OrgConn, api.AccessAskList](FeatureOrgAccessAsks, func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/access/asks"}, nil
	})
	const closeAsk = "org.access.ask_close"
	methods[closeAsk] = orgMethod[orgAccessAskClose, Empty](closeAsk, func(p orgAccessAskClose) (OrgRequest, error) {
		id, err := orgSegment("ask", p.Ask)
		return OrgRequest{Method: http.MethodDelete, Path: "/v1/access/asks/" + url.PathEscape(id)}, err
	})
}

package appwire

import (
	"net/http"
	"net/url"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgLinkUnfurl = "links.unfurl"

type orgLinkUnfurlParams struct {
	OrgConn
	factory.OrgLinkUnfurl
}

type orgLinkDismissParams struct {
	orgDirectParams
	Message  string `json:"message"`
	Revision *int   `json:"revision"`
}

func init() {
	methods[FeatureOrgLinkUnfurl] = orgMethod[orgLinkUnfurlParams, factory.OrgLinkPreview](FeatureOrgLinkUnfurl, func(p orgLinkUnfurlParams) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: "/v1/links/unfurl", Body: p.OrgLinkUnfurl}, nil
	})
	const dismiss = "links.unfurl.dismiss"
	methods[dismiss] = orgMethod[orgLinkDismissParams, factory.OrgDirectMessage](dismiss, func(p orgLinkDismissParams) (OrgRequest, error) {
		path, err := p.path()
		if err != nil {
			return OrgRequest{}, err
		}
		message, err := orgSegment("message", p.Message)
		if err != nil {
			return OrgRequest{}, err
		}
		rev, err := orgMessageRevision(p.Revision)
		return OrgRequest{Method: http.MethodDelete, Path: path + "/" + url.PathEscape(message) + "/unfurl", IfMatch: rev}, err
	})
}

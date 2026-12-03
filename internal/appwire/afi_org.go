package appwire

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const (
	FeatureAfiAskContext        = "ask-context"
	FeatureAfiBrief             = "afi_brief"
	FeatureAfiToday             = "afi_today"
	FeatureAfiTodayCapture      = "afi_today_capture"
	FeatureAfiSources           = "afi_sources"
	FeatureAfiSourceConnections = "afi_source_connections"
)

type afiSpaceParams struct {
	OrgConn
	Space string `json:"space"`
}

type afiQuoteParams struct {
	OrgConn
	factory.AfiBriefSettings
	Rev *int `json:"rev"`
}

type afiConfigureParams struct {
	OrgConn
	factory.AfiBriefConfigure
	Rev *int `json:"rev"`
}

type afiTodayParams struct {
	afiSpaceParams
	Date     string `json:"date,omitempty"`
	Timezone string `json:"timezone"`
}

type afiCaptureParams struct {
	OrgConn
	factory.AfiCapture
	Rev *int `json:"rev"`
}

type afiSourceConnectionParams struct {
	OrgConn
	factory.AfiConnectionRequest
	Rev *int `json:"rev"`
}

type afiSourceParams struct {
	OrgConn
	factory.AfiSourceSettings
	Rev *int `json:"rev"`
}

type afiBriefResult struct {
	factory.AfiBriefQuote
	Entries []factory.AfiBriefEntry `json:"entries"`
}

type afiDays struct {
	Days []factory.AfiToday `json:"days"`
}
type afiSourceList struct {
	Sources []factory.AfiSource `json:"sources"`
}

func afiOrgCall[T any](e Engine, name string, conn OrgConn, request OrgRequest) (*T, error) {
	var out T
	o, err := factoryOrgOf(e, name)
	if err != nil {
		return nil, err
	}
	id, err := conn.id()
	if err != nil {
		return nil, err
	}
	ctx, cancel := factoryCall()
	defer cancel()
	err = o.FactoryOrgCall(ctx, id, request, &out)
	return &out, err
}

func afiWriteRequest(method, path string, rev *int, body any) (OrgRequest, error) {
	if rev == nil || *rev < 0 {
		return OrgRequest{}, Errorf(CodeBadParams, "send the current Afi revision")
	}
	return OrgRequest{Method: method, Path: "/v1/afi/" + path, Body: body, IfMatch: strconv.Itoa(*rev)}, nil
}

func afiReadRequest(path, space string, query url.Values) OrgRequest {
	if query == nil {
		query = url.Values{}
	}
	query.Set("space", space)
	return OrgRequest{Method: http.MethodGet, Path: "/v1/afi/" + path + "?" + query.Encode()}
}

type afiAskParams struct {
	OrgConn
	AskID string `json:"askId"`
}

func init() {
	methods["afi.asks.context"] = typed(func(e Engine, p afiAskParams) (*factory.AfiAskContext, error) {
		req := OrgRequest{Method: http.MethodGet, Path: "/v1/afi/asks/" + url.PathEscape(p.AskID) + "/context"}
		return afiOrgCall[factory.AfiAskContext](e, "afi.asks.context", p.OrgConn, req)
	})
	methods["afi.asks.thread"] = typed(func(e Engine, p afiAskParams) (*factory.AfiAskThread, error) {
		req := OrgRequest{Method: http.MethodPost, Path: "/v1/afi/asks/" + url.PathEscape(p.AskID) + "/thread"}
		return afiOrgCall[factory.AfiAskThread](e, "afi.asks.thread", p.OrgConn, req)
	})
	methods["afi.brief.quote"] = typed(func(e Engine, p afiQuoteParams) (*factory.AfiBriefQuote, error) {
		req, err := afiWriteRequest(http.MethodPost, "brief/quote", p.Rev, p.AfiBriefSettings)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiBriefQuote](e, "afi.brief.quote", p.OrgConn, req)
	})
	methods["afi.brief.configure"] = typed(func(e Engine, p afiConfigureParams) (*factory.AfiBriefQuote, error) {
		req, err := afiWriteRequest(http.MethodPut, "brief/configure", p.Rev, p.AfiBriefConfigure)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiBriefQuote](e, "afi.brief.configure", p.OrgConn, req)
	})
	methods["afi.brief.get"] = typed(func(e Engine, p afiSpaceParams) (*afiBriefResult, error) {
		return afiOrgCall[afiBriefResult](e, "afi.brief.get", p.OrgConn, afiReadRequest("brief", p.Space, nil))
	})
	methods["afi.today.quote"] = typed(func(e Engine, p afiCaptureParams) (*factory.AfiCaptureQuote, error) {
		req, err := afiWriteRequest(http.MethodPost, "today/quote", p.Rev, p.AfiCaptureSettings)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiCaptureQuote](e, "afi.today.quote", p.OrgConn, req)
	})
	methods["afi.today.capture"] = typed(func(e Engine, p afiCaptureParams) (*factory.AfiToday, error) {
		req, err := afiWriteRequest(http.MethodPost, "today/capture", p.Rev, p.AfiCapture)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiToday](e, "afi.today.capture", p.OrgConn, req)
	})
	methods["afi.today.list"] = typed(func(e Engine, p afiTodayParams) (*afiDays, error) {
		req := afiReadRequest("today", p.Space, url.Values{"date": {p.Date}, "timezone": {p.Timezone}})
		return afiOrgCall[afiDays](e, "afi.today.list", p.OrgConn, req)
	})
	methods["afi.today.get"] = typed(func(e Engine, p afiTodayParams) (*factory.AfiToday, error) {
		if _, err := time.Parse(time.DateOnly, p.Date); err != nil {
			return nil, Errorf(CodeBadParams, "send a date in YYYY-MM-DD format")
		}
		req := afiReadRequest("today/"+p.Date, p.Space, url.Values{"timezone": {p.Timezone}})
		return afiOrgCall[factory.AfiToday](e, "afi.today.get", p.OrgConn, req)
	})
	methods["afi.sources.connect"] = typed(func(e Engine, p afiSourceConnectionParams) (*factory.AfiConnectStart, error) {
		req, err := afiWriteRequest(http.MethodPost, "sources/connect", p.Rev, p.AfiConnectionRequest)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiConnectStart](e, "afi.sources.connect", p.OrgConn, req)
	})
	methods["afi.sources.connect_finish"] = typed(func(e Engine, p afiSourceConnectionParams) (*factory.AfiConnection, error) {
		req, err := afiWriteRequest(http.MethodPost, "sources/connect/finish", p.Rev, p.AfiConnectionRequest)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiConnection](e, "afi.sources.connect_finish", p.OrgConn, req)
	})
	methods["afi.sources.revoke"] = typed(func(e Engine, p afiSourceConnectionParams) (*factory.AfiConnection, error) {
		req, err := afiWriteRequest(http.MethodDelete, "sources/connection", p.Rev, p.AfiConnectionRequest)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiConnection](e, "afi.sources.revoke", p.OrgConn, req)
	})
	methods["afi.sources.list"] = typed(func(e Engine, p afiSpaceParams) (*afiSourceList, error) {
		return afiOrgCall[afiSourceList](e, "afi.sources.list", p.OrgConn, afiReadRequest("sources", p.Space, nil))
	})
	methods["afi.sources.configure"] = typed(func(e Engine, p afiSourceParams) (*factory.AfiSource, error) {
		req, err := afiWriteRequest(http.MethodPut, "sources/configure", p.Rev, p.AfiSourceSettings)
		if err != nil {
			return nil, err
		}
		return afiOrgCall[factory.AfiSource](e, "afi.sources.configure", p.OrgConn, req)
	})
	methods["afi.sources.snapshot"] = typed(func(e Engine, p afiSpaceParams) (*afiSourceList, error) {
		return afiOrgCall[afiSourceList](e, "afi.sources.snapshot", p.OrgConn, afiReadRequest("sources/snapshot", p.Space, nil))
	})
}

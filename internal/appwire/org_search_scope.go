package appwire

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// FactoryOrgReadScoper binds transport credentials for a composed read.
type FactoryOrgReadScoper interface {
	FactoryOrgReadScope(context.Context, string) (context.Context, func() error, error)
}

func orgSearchScope(ctx context.Context, o FactoryOrg, conn string) (context.Context, func() error, error) {
	if bound, ok := o.(FactoryOrgReadScoper); ok {
		return bound.FactoryOrgReadScope(ctx, conn)
	}
	return nil, nil, Errorf(CodeUnknownMethod, "this engine does not bind organization reads to one caller")
}

func searchRefRead(ctx context.Context, o FactoryOrg, conn, path string, crew bool, out any) error {
	return o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet,
		Path: "/v1/searchref" + strings.TrimPrefix(path, "/v1"), TaskCrewDoer: crew,
		MaxAnswer: 1 << 20}, out)
}

func checkOrgSearchReply[R any](result **R, err *error, check func() error) {
	if *err == nil {
		if failure := check(); failure != nil {
			*result, *err = nil, failure
		}
	}
}

func searchRefWorkPath(workstream, query string) string {
	params := url.Values{}
	if workstream != "" {
		params.Set("workstream", workstream)
	}
	if query != "" {
		params.Set("query", query)
	}
	if len(params) == 0 {
		return "/v1/work"
	}
	return "/v1/work?" + params.Encode()
}

// People RPCs predate the passive routes. The first passive read doubles as a
// capability probe; an older Factory answers with its missing-endpoint receipt.
func peopleReader(ctx context.Context, o FactoryOrg, conn string, allowLegacy bool) func(string, string, bool, any) error {
	probe := allowLegacy
	legacy := false
	return func(path, oldPath string, crew bool, out any) error {
		if !legacy {
			err := searchRefRead(ctx, o, conn, path, crew, out)
			var wire *Error
			missing := probe && errors.As(err, &wire) && wire.Code == CodeNotFound && wire.Message == api.EndpointNotFound
			probe = false
			if !missing {
				return err
			}
			legacy = true
		}
		return o.FactoryOrgCall(ctx, conn, OrgRequest{Method: http.MethodGet, Path: oldPath, TaskCrewDoer: crew}, out)
	}
}

func searchRefRelatedPath(workstream string, people []string, askedBy string) string {
	params := url.Values{}
	if workstream != "" {
		params.Set("workstream", workstream)
	}
	for _, person := range people {
		params.Add("person", person)
	}
	if askedBy != "" {
		params.Set("asked_by", askedBy)
	}
	return "/v1/work?" + params.Encode()
}

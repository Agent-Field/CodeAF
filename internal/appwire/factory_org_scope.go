package appwire

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── WHAT AN ORGANIZATION'S AGENTS RUN ON, AND A PERSON'S OWN KEYS ─────────
//
//	factory.org_scope       OrgConn          -> OrgScope  GET    /v1/org/scope (any signed-in person)
//	factory.my_keys         OrgConn          -> MyKeys    GET    /v1/hosted/keys
//	factory.my_key_set      MyKeySetParams   -> {}        PUT    /v1/hosted/keys/{provider}
//	factory.my_key_delete   MyKeyParams      -> {}        DELETE /v1/hosted/keys/{provider}
//
// factory.org_scope (hello word "org_scope") is what any member may know
// about the organization's server: the model its agents answer on and
// whether the organization's key pays, where they run, what they reach, and
// whether the server keeps a person's own keys ([api.OrgScope]). It never
// carries a key or who set one; the server names the GitHub login it acts as
// to the operator only.
//
// The three key methods (hello word "org_my_keys") are the caller's OWN keys
// on the organization's server: a model key or a GitHub token, kept sealed
// and answered back only as {provider, last4, at, source}. Any sign-in works;
// the server keys them on the signed-in person and nobody else's are read.
// A server that cannot keep keys refuses a set as conflict.

// FeatureOrgScope is the hello word for factory.org_scope.
const FeatureOrgScope = "org_scope"

// FeatureOrgMyKeys is the hello word for factory.my_keys, my_key_set and
// my_key_delete.
const FeatureOrgMyKeys = "org_my_keys"

// OrgScope is the server's answer, passed through whole.
type OrgScope = api.OrgScope

// MyKey is one of the caller's own keys as a screen may show it. Source is
// "own" (the person saved it) or "sign-in" (kept from their GitHub sign-in).
type MyKey struct {
	Provider string `json:"provider"`
	Last4    string `json:"last4"`
	At       string `json:"at"`
	Source   string `json:"source"`
}

// MyKeys is every key the caller keeps on the server.
type MyKeys struct {
	Keys []MyKey `json:"keys"`
}

// MyKeyParams names one provider.
type MyKeyParams struct {
	OrgConn
	Provider string `json:"provider"`
}

// MyKeySetParams is the key the caller hands the server.
type MyKeySetParams struct {
	OrgConn
	Provider string `json:"provider"`
	Key      string `json:"key"`
}

func myKeyPath(provider string) (string, error) {
	p, err := orgSegment("provider", provider)
	if err != nil {
		return "", err
	}
	return "/v1/hosted/keys/" + url.PathEscape(p), nil
}

func init() {
	methods["factory.org_scope"] = filled(orgMethod[OrgConn, OrgScope]("factory.org_scope", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/org/scope"}, nil
	}), func(s *OrgScope) {
		if s.PersonalKeys.Providers == nil {
			s.PersonalKeys.Providers = []string{}
		}
	})
	methods["factory.my_keys"] = filled(orgMethod[OrgConn, MyKeys]("factory.my_keys", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/hosted/keys"}, nil
	}), func(k *MyKeys) {
		if k.Keys == nil {
			k.Keys = []MyKey{}
		}
	})
	methods["factory.my_key_set"] = orgMethod[MyKeySetParams, Empty]("factory.my_key_set", func(p MyKeySetParams) (OrgRequest, error) {
		path, err := myKeyPath(p.Provider)
		if err != nil {
			return OrgRequest{}, err
		}
		key := strings.TrimSpace(p.Key)
		if key == "" || len(key) > 512 || strings.ContainsAny(key, " \t\r\n") {
			return OrgRequest{}, Errorf(CodeBadParams, "key is one word of at most 512 characters")
		}
		return OrgRequest{Method: http.MethodPut, Path: path, Body: map[string]string{"key": key}}, nil
	})
	methods["factory.my_key_delete"] = orgMethod[MyKeyParams, Empty]("factory.my_key_delete", func(p MyKeyParams) (OrgRequest, error) {
		path, err := myKeyPath(p.Provider)
		return OrgRequest{Method: http.MethodDelete, Path: path}, err
	})
}

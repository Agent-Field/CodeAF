package appwire

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ── ORGANIZATION ADD-ONS ───────────────────────────────────────────────────
//
//	factory.org_addons     OrgConn             -> OrgAddons     GET  /v1/org
//	factory.org_addon_code OrgAddonCodeParams  -> OrgAddonCode  POST /v1/addons/{id}/code
//
// An organization announces add-on web apps on GET /v1/org; older servers omit
// the field and factory.org_addons answers an empty list. Entries whose id or
// url violate the add-on schema are dropped here as defense in depth, and
// factory.org_addon_code refuses any mint answer whose origin does not match
// the scheme+host of the announced add-on's url. Minted codes are never logged.

// FeatureOrgAddons is the hello word for factory.org_addons and
// factory.org_addon_code. An organization's server says the same word in
// GET /v1/features when at least one add-on is configured.
const FeatureOrgAddons = api.FeatureOrgAddons

var orgAddonIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// OrgAddon is one web application an organization announces to its signed-in members.
type OrgAddon struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
	URL  string `json:"url"`
}

// OrgAddons is the answer to factory.org_addons: always an array ([] when none
// or when the server omits the field).
type OrgAddons struct {
	Addons []OrgAddon `json:"addons"`
}

// OrgAddonCodeParams asks the organization to mint a one-time handoff code for addon_id.
type OrgAddonCodeParams struct {
	OrgConn
	AddonID string `json:"addon_id"`
}

// OrgAddonCode is the answer to factory.org_addon_code: the single-use code,
// its lifetime in seconds, and the add-on's origin.
type OrgAddonCode struct {
	Code      string `json:"code"`
	ExpiresIn int    `json:"expires_in"`
	Origin    string `json:"origin"`
}

func validateOrgAddonURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("url must be an absolute web address")
	}
	if u.User != nil {
		return "", errors.New("url must not contain credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	switch scheme {
	case "https":
	case "http":
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return "", errors.New("http url is allowed only for localhost, 127.0.0.1 or ::1")
		}
	default:
		return "", errors.New("url scheme must be https (or http for localhost/127.0.0.1/::1)")
	}
	port := u.Port()
	if port != "" && !((scheme == "https" && port == "443") || (scheme == "http" && port == "80")) {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host, nil
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func filterOrgAddons(in []OrgAddon) []OrgAddon {
	out := []OrgAddon{}
	seen := make(map[string]bool, len(in))
	for _, a := range in {
		if !orgAddonIDPattern.MatchString(a.ID) || seen[a.ID] {
			continue
		}
		name := strings.TrimSpace(a.Name)
		if n := utf8.RuneCountInString(name); n < 1 || n > 40 || hasControlRune(name) {
			continue
		}
		rawURL := strings.TrimSpace(a.URL)
		if _, err := validateOrgAddonURL(rawURL); err != nil {
			continue
		}
		seen[a.ID] = true
		out = append(out, OrgAddon{ID: a.ID, Name: name, Icon: strings.TrimSpace(a.Icon), URL: rawURL})
	}
	return out
}

func init() {
	methods["factory.org_addons"] = filled(orgMethod[OrgConn, OrgAddons]("factory.org_addons", func(OrgConn) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodGet, Path: "/v1/org"}, nil
	}), func(a *OrgAddons) {
		a.Addons = filterOrgAddons(a.Addons)
	})
	methods["factory.org_addon_code"] = typed(func(e Engine, p OrgAddonCodeParams) (*OrgAddonCode, error) {
		o, err := factoryOrgOf(e, "factory.org_addon_code")
		if err != nil {
			return nil, err
		}
		connID, err := p.id()
		if err != nil {
			return nil, err
		}
		if !orgAddonIDPattern.MatchString(p.AddonID) {
			return nil, Errorf(CodeBadParams, "addon_id must be 1 to 32 lowercase letters, digits or hyphens")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		var announced OrgAddons
		if err := o.FactoryOrgCall(ctx, connID, OrgRequest{Method: http.MethodGet, Path: "/v1/org"}, &announced); err != nil {
			return nil, err
		}
		var wantOrigin string
		for _, a := range filterOrgAddons(announced.Addons) {
			if a.ID == p.AddonID {
				wantOrigin, _ = validateOrgAddonURL(a.URL)
				break
			}
		}
		if wantOrigin == "" {
			return nil, Errorf(CodeNotFound, "add-on not found")
		}
		var out OrgAddonCode
		if err := o.FactoryOrgCall(ctx, connID, OrgRequest{Method: http.MethodPost, Path: "/v1/addons/" + p.AddonID + "/code"}, &out); err != nil {
			return nil, err
		}
		if out.Origin != wantOrigin {
			return nil, Errorf(CodeEngine, "add-on sign-in origin does not match the announced add-on url")
		}
		return &out, nil
	})
}

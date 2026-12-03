package appwire

import "github.com/Agent-Field/codeaf/internal/factory"

// FeatureLinksUnfurlLocal names an engine that serves links.unfurl_local: a
// Personal chat's link preview, fetched by this computer only for a site the
// person allowed.
const FeatureLinksUnfurlLocal = "links.unfurl_local"

// LocalLinkUnfurler fetches one public page's preview for a consented site.
type LocalLinkUnfurler interface {
	LinkUnfurlLocal(factory.OrgLinkUnfurl) (factory.OrgLinkPreview, error)
}

func init() {
	// links.unfurl_local {url, consent_site} answers the organization
	// preview's shape {resolved_url, provider_key, title, description,
	// metadata: {site}}. consent_site must be the URL's exact host: the person
	// allowed previews from that site. Nothing is fetched otherwise.
	methods[FeatureLinksUnfurlLocal] = typed(func(e Engine, p factory.OrgLinkUnfurl) (*factory.OrgLinkPreview, error) {
		if p.URL == "" || len(p.URL) > 4096 || p.ConsentSite == "" || len(p.ConsentSite) > 253 {
			return nil, Errorf(CodeBadParams, "name the link and the site you allowed previews from")
		}
		u, ok := e.(LocalLinkUnfurler)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not preview links")
		}
		out, err := u.LinkUnfurlLocal(p)
		if err != nil {
			return nil, err
		}
		return &out, nil
	})
}

func withLocalLinksFeature(h Hello, e Engine) Hello {
	if _, ok := e.(LocalLinkUnfurler); ok {
		h = withFeature(h, FeatureLinksUnfurlLocal)
	}
	return h
}

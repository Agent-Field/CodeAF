package factory

// OrgLinkUnfurl asks for one public page with the viewer's explicit permission
// to contact its exact HTTPS host.
type OrgLinkUnfurl struct {
	URL         string `json:"url"`
	ConsentSite string `json:"consent_site"`
}

type OrgLinkPreview struct {
	ResolvedURL string          `json:"resolved_url"`
	ProviderKey string          `json:"provider_key"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Metadata    OrgLinkMetadata `json:"metadata"`
}

type OrgLinkMetadata struct {
	Site string `json:"site"`
}

type OrgAgentUnfurlDismissed struct {
	Turn            string `json:"turn"`
	Revision        int    `json:"revision"`
	UnfurlDismissed bool   `json:"unfurl_dismissed"`
}

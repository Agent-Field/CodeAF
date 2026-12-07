package serve

import (
	"context"
	"errors"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// Refusals of FetchLinkPreview.
var (
	ErrLinkPreviewURL     = errors.New("enter an HTTPS URL on a public site")
	ErrLinkPreviewConsent = errors.New("allow link previews for this site first")
	ErrLinkPreviewNone    = errors.New("this site did not provide a link preview")
)

// FetchLinkPreview reads one public page's title and description for a
// person who allowed previews from exactly its host (consentSite). It is the
// organization route's own fetch: HTTPS only, public addresses only, at most
// four redirects and only on the same host, 256 KiB of the page's head.
func FetchLinkPreview(ctx context.Context, raw, consentSite string) (factory.OrgLinkPreview, error) {
	u, ok := previewURL(raw)
	if !ok {
		return factory.OrgLinkPreview{}, ErrLinkPreviewURL
	}
	if !strings.EqualFold(consentSite, u.Hostname()) {
		return factory.OrgLinkPreview{}, ErrLinkPreviewConsent
	}
	preview, err := fetchOrgLink(ctx, orgLinkClient(u.Hostname()), u)
	if err != nil {
		return factory.OrgLinkPreview{}, ErrLinkPreviewNone
	}
	return preview, nil
}

package serve

import (
	"context"
	"errors"
	"testing"
)

// A Personal preview is refused before any network use unless the URL is
// HTTPS on a public name and the person allowed exactly that site.
func TestFetchLinkPreviewRefusesWithoutConsentOrAPublicHTTPSURL(t *testing.T) {
	for raw, site := range map[string]string{
		"http://example.com/a":     "example.com",
		"https://localhost/a":      "localhost",
		"https://10.0.0.1/a":       "10.0.0.1",
		"https://user@example.com": "example.com",
	} {
		if _, err := FetchLinkPreview(context.Background(), raw, site); !errors.Is(err, ErrLinkPreviewURL) {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if _, err := FetchLinkPreview(context.Background(), "https://example.com/a", "other.example"); !errors.Is(err, ErrLinkPreviewConsent) {
		t.Fatalf("consent for another site: %v", err)
	}
}

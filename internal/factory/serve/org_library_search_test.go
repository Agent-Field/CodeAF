package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrgLibrarySearchFindsBodyMatchesAtTheirPageHeadings(t *testing.T) {
	o := newWSOrg(t)
	o.do(t, "santosh", "POST", "/v1/library", -1, api.OrgLibraryNew{
		Title: "Guide", Body: "🙂\n## Notes\nLaunch and LAUNCH",
	}, 201, nil)
	var result struct {
		Pages []struct {
			Title   string
			Matches []struct {
				Field        string
				Start, End   int
				SectionStart *int `json:"section_start"`
			}
		}
	}
	o.do(t, "mia", "GET", "/v1/library/search?query=launch", -1, nil, 200, &result)
	if len(result.Pages) != 1 || result.Pages[0].Title != "Guide" {
		t.Fatalf("Library search = %+v", result)
	}
	matches := result.Pages[0].Matches
	if len(matches) != 2 || matches[0].Field != "body" || matches[0].Start != 12 ||
		matches[0].End != 18 || matches[1].Start != 23 || matches[1].End != 29 ||
		matches[0].SectionStart == nil || *matches[0].SectionStart != 3 ||
		matches[1].SectionStart == nil || *matches[1].SectionStart != 3 {
		t.Fatalf("page match offsets = %+v", matches)
	}
}

func TestOrgLibrarySearchHonorsCanceledRequest(t *testing.T) {
	o := newWSOrg(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequestWithContext(ctx, "GET", "/v1/library/search?query=launch", nil)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("Authorization", "Bearer "+o.tokens["mia"])
	w := httptest.NewRecorder()
	o.h.ServeHTTP(w, r)
	if w.Code != http.StatusRequestTimeout {
		t.Fatalf("canceled search = %d, want 408", w.Code)
	}
}

package serve

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTeamCollectionRequiresMembershipPolicyAndRevision(t *testing.T) {
	o := newWSOrg(t)
	const base = "/v1/teams/tm_growth/collections"
	var made struct {
		ID           string
		Owner        string
		Organization string
		Revision     int
	}
	o.do(t, "abir", "GET", base, -1, nil, 403, nil)
	o.do(t, "mia", "POST", base, 0, map[string]string{"name": "Release"}, 201, &made)
	if made.ID == "" || made.Owner != "mia" || made.Organization == "" || made.Revision != 1 {
		t.Fatalf("collection: %+v", made)
	}
	path := base + "/" + made.ID
	o.do(t, "abir", "GET", path, -1, nil, 403, nil)
	o.do(t, "abir", "PUT", path, 1, map[string]string{"name": "Outside"}, 403, nil)
	o.do(t, "santosh", "PUT", path, 1, map[string]string{"name": "Other"}, 403, nil)
	o.do(t, "mia", "PUT", path, 0, map[string]string{"name": "Other"}, 409, nil)
	o.do(t, "owner", "PUT", "/v1/teams/tm_growth/resources", 0, map[string][]string{"collections": {}}, 200, nil)
	o.do(t, "mia", "GET", path, -1, nil, 403, nil)
	o.do(t, "mia", "PUT", path, 1, map[string]string{"name": "Other"}, 403, nil)
	o.do(t, "owner", "PUT", "/v1/teams/tm_growth/resources", 1, map[string][]string{"collections": {made.ID}}, 200, nil)
	o.do(t, "santosh", "GET", path, -1, nil, 200, nil)
	o.do(t, "mia", "PUT", path, 1, map[string]string{"name": "Updated"}, 200, &made)
	if made.Revision != 2 {
		t.Fatalf("revision: %+v", made)
	}
	o.do(t, "mia", "DELETE", path, 1, nil, 409, nil)
	o.do(t, "mia", "DELETE", path, 2, nil, 204, nil)
}

func TestTeamCollectionRetryRechecksMembership(t *testing.T) {
	o := newWSOrg(t)
	send := func(status int) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/v1/teams/tm_growth/collections", strings.NewReader(`{"name":"Release"}`))
		r.Header.Set("Authorization", "Bearer "+o.tokens["mia"])
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", "0")
		r.Header.Set("Idempotency-Key", "first-team-collection")
		w := httptest.NewRecorder()
		o.h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("create retry: %d, want %d: %s", w.Code, status, w.Body)
		}
		return w.Body.String()
	}
	first := send(201)
	if send(201) != first {
		t.Fatal("identical create replay changed its receipt")
	}
	o.do(t, "owner", "DELETE", "/v1/teams/tm_growth/members/mia", -1, nil, 200, nil)
	send(403)
}

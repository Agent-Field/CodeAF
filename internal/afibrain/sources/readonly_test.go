package sources

import (
	"context"
	"net/http"
	"regexp"
	"testing"
	"time"
)

// readOnlyCalls are the documented read-only calls the sources may make:
// Gmail users.getProfile, users.messages.list, users.messages.get and
// users.history.list; Calendar events.list.
var readOnlyCalls = []*regexp.Regexp{
	regexp.MustCompile(`^/users/me/profile$`),
	regexp.MustCompile(`^/users/me/messages$`),
	regexp.MustCompile(`^/users/me/messages/[^/]+$`),
	regexp.MustCompile(`^/users/me/history$`),
	regexp.MustCompile(`^/calendars/[^/]+/events$`),
}

// readOnly fails the test on any call that is not a GET of a read-only
// endpoint: no modify, trash, send, draft, label, insert, patch or delete.
type readOnly struct {
	t    *testing.T
	next http.RoundTripper
	n    int
}

func (r *readOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	r.n++
	ok := false
	for _, re := range readOnlyCalls {
		ok = ok || re.MatchString(req.URL.Path)
	}
	if req.Method != http.MethodGet || !ok {
		r.t.Errorf("a source wrote or reached past the read-only API: %s %s", req.Method, req.URL.Path)
	}
	return r.next.RoundTrip(req)
}

// THE SOURCES ONLY READ (shadow mode relies on it): every Gmail and Calendar
// call, first poll, incremental poll and restart alike, is a GET of a
// documented read-only list or get.
func TestSourcesOnlyRead(t *testing.T) {
	ctx := context.Background()
	gf := &fakeGmail{}
	gsrv := gf.server(t)
	defer gsrv.Close()
	gguard := &readOnly{t: t, next: gsrv.Client().Transport}
	g := &GmailSource{Client: &http.Client{Transport: gguard}, BaseURL: gsrv.URL}
	for _, cursor := range []string{"", "500", "1"} { // first poll, history, a cursor Gmail forgot
		if _, _, err := g.Poll(ctx, cursor); err != nil {
			t.Fatalf("gmail poll %q: %v", cursor, err)
		}
	}
	cf := &fakeCalendar{}
	csrv := cf.server(t)
	defer csrv.Close()
	cguard := &readOnly{t: t, next: csrv.Client().Transport}
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	c := &CalendarSource{Client: &http.Client{Transport: cguard}, BaseURL: csrv.URL, Now: func() time.Time { return now }}
	for _, cursor := range []string{"", "s2", "stale"} {
		if _, _, err := c.Poll(ctx, cursor); err != nil {
			t.Fatalf("calendar poll %q: %v", cursor, err)
		}
	}
	if gguard.n < 5 || cguard.n < 4 {
		t.Fatalf("calls seen: gmail %d calendar %d", gguard.n, cguard.n)
	}
}

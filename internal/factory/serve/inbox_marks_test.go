package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

func inboxText(s string) *string { return &s }

func TestInboxMarksOrganizationRequiresSignedInProfile(t *testing.T) {
	for _, credential := range []string{"plain token", "host token"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			t.Run(credential+"/"+method, func(t *testing.T) {
				org := newWSOrg(t, func(seam *factory.Seam) {
					seam.GitHub = func(context.Context) (factory.GitHubLink, error) {
						return factory.GitHubLink{Login: "owner", Via: factory.ViaToken}, nil
					}
				})
				row, err := tokens.Mint()
				if err != nil {
					t.Fatal(err)
				}
				if err := tokens.Add(org.cfg.TokensPath, row); err != nil {
					t.Fatal(err)
				}
				token := row.Token
				if credential == "host token" {
					token = org.cfg.AccessToken
				}
				const path = "/v1/profile/inbox-marks"
				var before factory.InboxMarks
				org.do(t, "owner", http.MethodPost, path, -1, map[string]any{"marks": []map[string]any{
					{"key": "task/owner", "read": "3", "done": "3", "snooze_until": org.now.Add(time.Hour).UnixMilli()},
				}}, http.StatusOK, &before)
				body := ""
				if method == http.MethodPost {
					body = `{"marks":[{"key":"task/owner","read":"4","done":"","snooze_until":0}]}`
				}
				w := identityRequest(org.h, method, path, body, token, nil)
				if w.Code != http.StatusForbidden {
					t.Errorf("a credential without a profile answered %d: %s", w.Code, w.Body)
				}
				if strings.Contains(w.Body.String(), "task/owner") {
					t.Errorf("a credential without a profile received the owner's marks: %s", w.Body)
				}
				var after factory.InboxMarks
				org.do(t, "owner", http.MethodGet, path, -1, nil, http.StatusOK, &after)
				if !slices.Equal(after.Marks, before.Marks) {
					t.Errorf("the owner's read, Done or reminder changed: before %+v, after %+v", before, after)
				}
				if activity := identityRequest(org.h, http.MethodGet, "/v1/profile/activity", "", token, nil); activity.Code != http.StatusOK {
					t.Errorf("the plain token's activity feed changed: %d %s", activity.Code, activity.Body)
				}
			})
		}
	}
}

func TestInboxMarksSoloOwnerCanUsePlainToken(t *testing.T) {
	f := peopleV2Setup(t, api.FactorySolo)
	f.h.seam.GitHub = func(context.Context) (factory.GitHubLink, error) {
		return factory.GitHubLink{Login: "owner", Via: factory.ViaToken}, nil
	}
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Add(f.cfg.TokensPath, row); err != nil {
		t.Fatal(err)
	}
	const path = "/v1/profile/inbox-marks"
	var wrote, read factory.InboxMarks
	f.request(t, http.MethodPost, path, row.Token, map[string]any{"marks": []map[string]any{
		{"key": "task/owner", "read": "3", "done": "3", "snooze_until": f.now.Add(time.Hour).UnixMilli()},
	}}, http.StatusOK, &wrote)
	f.request(t, http.MethodGet, path, row.Token, nil, http.StatusOK, &read)
	want := []factory.InboxMark{{Key: "task/owner", Read: "3", Done: "3", SnoozeUntil: f.now.Add(time.Hour).UnixMilli(), At: f.now.UnixMilli()}}
	if !slices.Equal(wrote.Marks, want) || !slices.Equal(read.Marks, want) {
		t.Fatalf("the solo owner's write and read: %+v, %+v; want %+v", wrote, read, want)
	}
}

// A PERSON READS AND WRITES ONLY THEIR OWN MARKS, every write is stamped with
// the server's clock, and a read since a moment hears only what changed from
// then; at is the clock the next read passes as since.
func TestInboxMarksArePersonalAndStampedByTheServer(t *testing.T) {
	org := newWSOrg(t, func(seam *factory.Seam) {
		seam.GitHub = func(context.Context) (factory.GitHubLink, error) {
			return factory.GitHubLink{Login: "owner", Via: factory.ViaToken}, nil
		}
	})
	const path = "/v1/profile/inbox-marks"
	var got factory.InboxMarks
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	if got.Marks == nil || len(got.Marks) != 0 || got.At != 0 {
		t.Fatalf("an empty read: %+v", got)
	}
	org.do(t, "abir", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{
		{Key: "task/ws/t1", Read: inboxText("3")}, {Key: "ask/a1", Done: inboxText("1")},
	}}, 200, &got)
	first := org.now.UnixMilli()
	if len(got.Marks) != 2 || got.Marks[0] != (factory.InboxMark{Key: "task/ws/t1", Read: "3", At: first}) || got.At != first {
		t.Fatalf("the write answered %+v", got)
	}

	org.now = org.now.Add(time.Minute)
	org.do(t, "abir", http.MethodPost, path, -1, map[string]any{"marks": []map[string]any{{"key": "task/ws/t1", "done": "3", "snooze_until": 99}}}, 200, &got)
	if got.Marks[0] != (factory.InboxMark{Key: "task/ws/t1", Read: "3", Done: "3", SnoozeUntil: 99, At: org.now.UnixMilli()}) {
		t.Fatalf("a partial write answered %+v", got)
	}
	org.do(t, "abir", http.MethodGet, path+"?since="+strconv.FormatInt(org.now.UnixMilli(), 10), -1, nil, 200, &got)
	if len(got.Marks) != 1 || got.Marks[0].Key != "task/ws/t1" || got.At != org.now.UnixMilli()+1 {
		t.Fatalf("since the last write: %+v", got)
	}
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	if len(got.Marks) != 2 {
		t.Fatalf("every mark: %+v", got)
	}

	// Another person's marks are theirs: mia sees none of abir's, and her
	// write to the same key leaves his alone.
	org.do(t, "mia", http.MethodGet, path, -1, nil, 200, &got)
	if len(got.Marks) != 0 {
		t.Fatalf("mia reads abir's marks: %+v", got)
	}
	org.do(t, "mia", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{{Key: "ask/a1", Done: inboxText("")}}}, 200, nil)
	org.do(t, "abir", http.MethodGet, path, -1, nil, 200, &got)
	for _, m := range got.Marks {
		if m.Key == "ask/a1" && m.Done != "1" {
			t.Fatalf("mia's write changed abir's mark: %+v", got)
		}
	}
	if marks, err := org.st.InboxMarks("mia", 0); err != nil || len(marks.Marks) != 1 || marks.Marks[0].Done != "" {
		t.Fatalf("mia's own mark: %+v %v", marks, err)
	}

	// A full read forgets the marks nobody wrote for the activity keep.
	if _, err := org.st.WriteInboxMarks("santosh", []factory.InboxMarkWrite{{Key: "old", Read: inboxText("1")}}, org.now.Add(-store.ActivityKeepFor-time.Second)); err != nil {
		t.Fatal(err)
	}
	org.do(t, "santosh", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{{Key: "new", Read: inboxText("1")}}}, 200, nil)
	org.do(t, "santosh", http.MethodGet, path+"?since=1", -1, nil, 200, &got)
	if len(got.Marks) != 2 {
		t.Fatalf("a read since a moment forgets nothing: %+v", got)
	}
	org.do(t, "santosh", http.MethodGet, path, -1, nil, 200, &got)
	if len(got.Marks) != 1 || got.Marks[0].Key != "new" {
		t.Fatalf("after the keep: %+v", got)
	}
}

// inboxClock is a server clock a test moves while requests are out.
type inboxClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *inboxClock) Now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *inboxClock) set(t time.Time) { c.mu.Lock(); defer c.mu.Unlock(); c.now = t }

// A WRITE KEPT A MOMENT AFTER A READ ANSWERED IS HEARD BY THE NEXT READ. The
// write reads the server's clock and then waits for the workstreams lock
// (held here by a projects' edit); a read answers meanwhile, with the clock
// moved on; the write is kept once the lock is let go. A read since the at
// that read answered must hear it: at is just past the newest mark the read
// saw, not the clock when it answered.
func TestInboxMarksAReadNeverSkipsAWriteKeptJustAfterIt(t *testing.T) {
	org := newWSOrg(t)
	const path = "/v1/profile/inbox-marks"
	clock := &inboxClock{now: org.now}
	org.h.config.Now = clock.Now
	org.do(t, "abir", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{{Key: "task/a", Read: inboxText("1")}}}, 200, nil)

	held, release, edited := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := org.st.EditWorkstreams(func(factory.OrgWorkstreams) ([]string, error) {
			close(held)
			<-release
			return nil, nil
		})
		edited <- err
	}()
	<-held
	wrote := make(chan int, 1)
	go func() {
		body, _ := json.Marshal(factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{{Key: "task/b", Done: inboxText("1")}}})
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("Authorization", "Bearer "+org.tokens["abir"])
		w := httptest.NewRecorder()
		org.h.ServeHTTP(w, r)
		wrote <- w.Code
	}()
	// The write has read the clock and waits on the lock by now; a slower
	// machine only makes the old skip harder to see, never this test fail.
	time.Sleep(300 * time.Millisecond)
	clock.set(org.now.Add(time.Minute))
	var mid factory.InboxMarks
	org.do(t, "abir", http.MethodGet, path+"?since="+strconv.FormatInt(org.now.UnixMilli(), 10), -1, nil, 200, &mid)
	close(release)
	if err := <-edited; err != nil {
		t.Fatal(err)
	}
	if code := <-wrote; code != http.StatusOK {
		t.Fatalf("the write that waited answered %d", code)
	}
	var next factory.InboxMarks
	org.do(t, "abir", http.MethodGet, path+"?since="+strconv.FormatInt(mid.At, 10), -1, nil, 200, &next)
	heard := false
	for _, m := range next.Marks {
		heard = heard || m.Key == "task/b"
	}
	if !heard {
		t.Fatalf("the read before answered %+v; the read since its at missed the write kept after it: %+v", mid, next)
	}
}

// A WRITE OUTSIDE THE BOUNDS IS REFUSED WHOLE, and nothing of it is kept.
func TestInboxMarksRefuseWhatIsOutOfBounds(t *testing.T) {
	org := newWSOrg(t)
	const path = "/v1/profile/inbox-marks"
	many := make([]factory.InboxMarkWrite, factory.InboxMarksWriteMax+1)
	for i := range many {
		many[i] = factory.InboxMarkWrite{Key: "k" + strconv.Itoa(i)}
	}
	negative := int64(-1)
	for name, body := range map[string]factory.InboxMarksWrite{
		"too many":    {Marks: many},
		"empty key":   {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: ""}}},
		"long key":    {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: strings.Repeat("k", factory.InboxMarkKeyMax+1)}}},
		"long read":   {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: "x", Read: inboxText(strings.Repeat("r", factory.InboxMarkRevMax+1))}}},
		"long done":   {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: "x", Done: inboxText(strings.Repeat("d", factory.InboxMarkRevMax+1))}}},
		"before 1970": {Marks: []factory.InboxMarkWrite{{Key: "ok"}, {Key: "x", SnoozeUntil: &negative}}},
	} {
		t.Run(name, func(t *testing.T) {
			org.do(t, "abir", http.MethodPost, path, -1, body, 400, nil)
		})
	}
	org.do(t, "abir", http.MethodGet, path+"?since=soon", -1, nil, 400, nil)
	org.do(t, "abir", http.MethodGet, path+"?since=-5", -1, nil, 400, nil)
	org.do(t, "abir", http.MethodPost, path, -1, map[string]any{"marks": []map[string]any{{"key": "x", "seen": true}}}, 422, nil)
	if marks, err := org.st.InboxMarks("abir", 0); err != nil || len(marks.Marks) != 0 {
		t.Fatalf("a refused write kept %+v: %v", marks, err)
	}
	// The longest of everything is kept.
	full := factory.InboxMarkWrite{Key: strings.Repeat("k", factory.InboxMarkKeyMax), Read: inboxText(strings.Repeat("r", factory.InboxMarkRevMax)), Done: inboxText(strings.Repeat("d", factory.InboxMarkRevMax))}
	org.do(t, "abir", http.MethodPost, path, -1, factory.InboxMarksWrite{Marks: []factory.InboxMarkWrite{full}}, 200, nil)
}

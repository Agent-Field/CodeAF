package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	factorygithub "github.com/Agent-Field/codeaf/internal/factory/github"
	"github.com/Agent-Field/codeaf/internal/factory/reporead"
	"github.com/Agent-Field/codeaf/internal/factory/scout"
)

func scoutFloor(t *testing.T, look func(ctx context.Context, id int, refresh bool) (factory.Scout, bool, error)) *Handler {
	t.Helper()
	seam := factory.Seam{Load: func() (factory.Snapshot, error) {
		return factory.Snapshot{Items: []factory.Item{{ID: 5, Repo: "acme/api", Kind: factory.KindIssue, Title: "retry", State: factory.StateNew}},
			Repos: []factory.Repo{{Name: "acme/api"}}}, nil
	}}
	h := New(seam, Config{Address: "http://factory", Version: "test", Scout: look})
	t.Cleanup(h.Close)
	return h
}

func postScout(h *Handler, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v1/jobs/5/scout", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestLookCloserAnswersTheScoutAndWhetherItWasKept(t *testing.T) {
	var asked []bool
	h := scoutFloor(t, func(_ context.Context, id int, refresh bool) (factory.Scout, bool, error) {
		asked = append(asked, refresh)
		return factory.Scout{Plan: []string{"a"}, Calls: 2, Head: "abc"}, !refresh, nil
	})
	w := postScout(h, `{"refresh": true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var got api.ScoutLook
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Job != 5 || got.Cached || got.Scout.Calls != 2 || len(asked) != 1 || !asked[0] {
		t.Fatalf("look = %+v asked %v", got, asked)
	}
}

func TestLookCloserSaysItsLimitInWords(t *testing.T) {
	h := scoutFloor(t, func(context.Context, int, bool) (factory.Scout, bool, error) {
		return factory.Scout{}, false, scout.ErrDayLimit
	})
	w := postScout(h, `{}`)
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Daily limit for this repo reached") {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
}

func TestAFactoryWithoutAScoutSaysSo(t *testing.T) {
	h := scoutFloor(t, nil)
	if w := postScout(h, `{}`); w.Code == http.StatusOK {
		t.Fatalf("a factory with no scout answered %d", w.Code)
	}
}

func TestLookCloserRefusesMissingMemberGitHubAccessInWords(t *testing.T) {
	h := scoutFloor(t, func(context.Context, int, bool) (factory.Scout, bool, error) {
		return factory.Scout{}, false, factory.NeedsGitHubAccess{Repo: "acme/api"}
	})
	w := postScout(h, `{}`)
	body := w.Body.String()
	if w.Code != http.StatusConflict || !strings.Contains(body, "Add your GitHub access to start jobs on acme/api") || !strings.Contains(body, `"reason":"`+api.ReasonGitHubAccess+`"`) {
		t.Fatalf("missing github access = %d %s", w.Code, body)
	}
}

func TestTeamScoutWithoutCheckoutUsesMembersGitHubAccess(t *testing.T) {
	commit := strings.Repeat("b", 40)
	sc := newOrgRepoScene(t)
	sc.turnOn(t, "acme/api")
	var tokens, paths []string
	ghClient := &http.Client{
		Transport: fakeGitHubRepoTransport(t, commit, map[string]string{
			"src/delivery.go": "package src\n\nfunc Retry() {}\n",
			".env":            "TOKEN=secret\n",
		}, &tokens, &paths),
	}
	sc.h.config.GitHubHTTPClient = ghClient
	memberGitHub(t, map[string]string{"abir": "gh-abir"})

	it := func() int {
		w := sc.do("POST", "/v1/jobs", sc.abir, api.NewJob{Repo: "acme/api", Title: "Retry delivery", Source: factory.AskApp, Workstream: sc.ws.ID}, "")
		if w.Code != http.StatusCreated {
			t.Fatalf("create job = %d %s", w.Code, w.Body)
		}
		var created struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
			t.Fatal(err)
		}
		return created.ID
	}()
	memberReader := func(ctx context.Context, repo string) (*reporead.GitHubReader, error) {
		tok, member, err := factorygithub.Member(ctx)
		if !member {
			return nil, reporead.ErrNotCloned
		}
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(tok) == "" {
			return nil, factory.NeedsGitHubAccess{Repo: repo}
		}
		return reporead.NewGitHubReader(repo, reporead.GitHubOptions{Token: tok, Client: ghClient})
	}
	turns := []string{
		`{"tool": "tree", "path": ""}`,
		`{"answer": {"files": [{"path": "src/delivery.go", "why": "Retry lives here"}], "plan": ["a", "b", "c"], "unknowns": []}}`,
	}
	turn := 0
	door := scout.Door{
		Floor: sc.st, Limits: scout.DefaultLimits, Now: time.Now,
		Head: func(ctx context.Context, repo string) (string, error) {
			if dir := sc.st.CheckoutDir(repo); strings.TrimSpace(dir) != "" {
				got, err := reporead.Read(ctx, dir, reporead.Request{Op: reporead.OpTree})
				if !errors.Is(err, reporead.ErrNotCloned) {
					return got.Commit, err
				}
			}
			reader, err := memberReader(ctx, repo)
			if err != nil {
				return "", err
			}
			return reader.Head(ctx)
		},
		Run: func(ctx context.Context, item factory.Item) (factory.Scout, error) {
			dir := sc.st.CheckoutDir(item.Repo)
			var look scout.Look
			if reporead.HasCheckout(ctx, dir) {
				look = func(ctx context.Context, req reporead.Request) (api.RepoRead, error) {
					return reporead.Read(ctx, dir, req)
				}
			} else {
				reader, err := memberReader(ctx, item.Repo)
				if err != nil {
					return factory.Scout{}, err
				}
				look = reader.Read
			}
			return scout.Run(ctx, item, look, func(_ context.Context, _ []scout.Message) (scout.Reply, error) {
				text := turns[min(turn, len(turns)-1)]
				turn++
				return scout.Reply{Text: text, USD: 0.01, Model: "test"}, nil
			}, scout.DefaultBudget)
		},
	}
	sc.cfg.Scout = door.Look
	sc.cfg.GitHubHTTPClient = ghClient
	sc.h.Close()
	sc.h = New(sc.h.seam, sc.cfg)
	t.Cleanup(sc.h.Close)

	// Member without GitHub access gets the words refusal, not not_cloned.
	w := sc.do("POST", "/v1/jobs/1/scout", sc.kim, map[string]any{}, "")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Add your GitHub access to start jobs on acme/api") || !strings.Contains(w.Body.String(), `"reason":"`+api.ReasonGitHubAccess+`"`) {
		t.Fatalf("kim scout without access = %d %s", w.Code, w.Body)
	}
	if len(tokens) != 0 {
		t.Fatalf("kim without access reached GitHub: %v", tokens)
	}

	// Member with GitHub access gets a Look closer answer via GitHub using their own token.
	w = sc.do("POST", "/v1/jobs/1/scout", sc.abir, map[string]any{}, "")
	if w.Code != http.StatusOK {
		t.Fatalf("abir scout = %d %s", w.Code, w.Body)
	}
	var got api.ScoutLook
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Job != it || len(got.Scout.Files) != 1 || got.Scout.Files[0].Path != "src/delivery.go" {
		t.Fatalf("abir scout look = %+v", got)
	}
	if len(tokens) == 0 {
		t.Fatal("expected GitHub calls for abir")
	}
	for _, tok := range tokens {
		if tok != "gh-abir" {
			t.Fatalf("GitHub called with %q; want abir's own access", tok)
		}
	}
}

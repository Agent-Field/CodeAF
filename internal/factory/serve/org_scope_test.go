package serve

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// ANY SIGNED-IN PERSON READS WHAT THE ORGANIZATION'S AGENTS RUN ON AND REACH.
// A member who signed in with a password reads the model and effort the
// server's agents answer on, where they run and that the organization pays,
// but never a key, its tail, or the login the server reaches GitHub as; the
// operator reads that login too. An unsigned caller reads nothing.
func TestOrgScopeTellsEveryMemberTheModelAndOnlyTheOperatorTheLogin(t *testing.T) {
	o := newPWOrgWith(t, func(s *factory.Seam, st *store.Store) {
		s.GitHub = func(context.Context) (factory.GitHubLink, error) {
			return factory.GitHubLink{Login: "acme-factory[bot]", Via: factory.ViaToken}, nil
		}
		if err := st.SetRepos([]string{"acme/api", "acme/web"}); err != nil {
			t.Fatal(err)
		}
	})
	o.h.config.WorkstreamAgent = func(context.Context, AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil }
	o.h.config.WorkstreamAgentModel = func(string) string { return "deepseek/deepseek-v4.1-flash:high" }
	operator := o.signUp(o.operatorLink(), "santosh", pwOperator)
	member := o.signUp(o.invite(operator), "abir", pwAbir)
	if w := o.do("PUT", "/v1/org/keys/openrouter", operator, api.OrgKeyPut{Key: testOrgKey}, ""); w.Code != 200 {
		t.Fatalf("set org key = %d %s", w.Code, w.Body)
	}

	read := func(token string) (api.OrgScope, string) {
		t.Helper()
		w := o.do("GET", "/v1/org/scope", token, nil, "")
		if w.Code != 200 {
			t.Fatalf("GET /v1/org/scope = %d %s", w.Code, w.Body)
		}
		var out api.OrgScope
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out, w.Body.String()
	}

	got, raw := read(member)
	want := api.OrgScopeModel{Model: "deepseek/deepseek-v4.1-flash", Effort: "high", Runner: "server", Provider: "openrouter", Payer: "org"}
	if got.Operator || got.Model != want {
		t.Fatalf("member read operator=%v model=%+v, want %+v", got.Operator, got.Model, want)
	}
	if got.Reach.GitHub == nil || !got.Reach.GitHub.Connected || got.Reach.GitHub.Login != "" || got.Reach.GitHub.Via != "" {
		t.Fatalf("member reads github %+v, want connected and no login", got.Reach.GitHub)
	}
	if got.Reach.Repositories != 2 || got.Reach.GitHosts != nil {
		t.Fatalf("member reads reach %+v, want 2 repositories and no git hosts", got.Reach)
	}
	if got.PersonalKeys.Served || !slices.Equal(got.PersonalKeys.Providers, []string{"openrouter", "github"}) {
		t.Fatalf("personal keys %+v", got.PersonalKeys)
	}
	if strings.Contains(raw, "WXYZ") || strings.Contains(raw, "acme-factory") || strings.Contains(raw, "santosh") {
		t.Fatalf("a member read a secret or who set it: %s", raw)
	}

	op, _ := read(operator)
	if !op.Operator || op.Reach.GitHub == nil || op.Reach.GitHub.Login != "acme-factory[bot]" || op.Model != want {
		t.Fatalf("operator read %+v", op)
	}

	if w := o.do("GET", "/v1/org/scope", "", nil, "192.0.2.1:1234"); w.Code != 401 {
		t.Fatalf("unsigned read = %d %s, want 401", w.Code, w.Body)
	}

	o.h.config.WorkstreamAgent = nil
	if none, _ := read(member); none.Model.Model != "" || none.Model.Effort != "" {
		t.Fatalf("a server that runs no agents named model %q effort %q", none.Model.Model, none.Model.Effort)
	}
}

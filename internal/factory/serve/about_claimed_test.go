package serve

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

func TestAboutClaimedAfterPasswordOperatorSignUp(t *testing.T) {
	o := newPWOrg(t)
	about := func(want bool) {
		t.Helper()
		w := o.do(http.MethodGet, "/v1/about", "", nil, "192.0.2.1:4000")
		var body map[string]json.RawMessage
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("about = %d %s", w.Code, w.Body)
		}
		if string(body["claimed"]) != map[bool]string{false: "false", true: "true"}[want] {
			t.Fatalf("claimed = %s, want %t", body["claimed"], want)
		}
		for _, key := range []string{"login", "username", "access_token", "tokens"} {
			if _, ok := body[key]; ok {
				t.Fatalf("about exposes %s", key)
			}
		}
	}
	about(false)
	link := o.operatorLink()
	about(false)
	o.signUp(link, "owner", pwOperator)
	claim, err := tokens.LoadOperator(o.cfg.TokensPath)
	if err != nil || claim.Login != "owner" {
		t.Fatalf("password operator claim = %+v, %v", claim, err)
	}
	about(true)
}

func TestAboutUnreadableClaimIsUnknown(t *testing.T) {
	o := newPWOrg(t)
	if err := os.WriteFile(filepath.Join(o.root, "operator.json"), []byte("invalid claim"), 0600); err != nil {
		t.Fatal(err)
	}
	w := o.do(http.MethodGet, "/v1/about", "", nil, "192.0.2.1:4000")
	var body map[string]json.RawMessage
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatalf("about = %d %s", w.Code, w.Body)
	}
	if _, ok := body["claimed"]; ok {
		t.Fatalf("unknown claim reported as known: %s", w.Body)
	}
}

func TestAboutOmitsClaimedOutsideTeam(t *testing.T) {
	for _, mode := range []string{"", api.FactorySolo} {
		t.Run(mode, func(t *testing.T) {
			o := newPWOrg(t)
			o.h.config.Mode = mode
			o.h.config.ServedBy = "tui"
			w := o.do(http.MethodGet, "/v1/about", "", nil, "192.0.2.1:4000")
			var body map[string]json.RawMessage
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil {
				t.Fatalf("about = %d %s", w.Code, w.Body)
			}
			if _, ok := body["claimed"]; ok {
				t.Fatalf("non-team about includes claimed: %s", w.Body)
			}
		})
	}
}

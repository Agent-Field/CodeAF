package serve

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/canvasrpc"
)

// AN ORGANIZATION'S SERVER SAYS WHICH OF THE NEWER ROUTES IT ANSWERS, in GET
// /v1/features, by the word an engine says in hello for the same methods: a
// client attached to an older server reads the list and does not offer what
// that server lacks. A canvas command line is said only where canvas-core
// runs, and a Factory on one person's computer says none of them.
func TestAnOrganizationListsItsActivityAppearanceAndCanvasCommandWords(t *testing.T) {
	org := newWSOrg(t)
	var got api.Features
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range []string{api.FeatureOrgActivity, api.FeatureInboxMarks, api.FeatureOrgProfileAppearance} {
		if !slices.Contains(got.Features, word) {
			t.Errorf("an organization did not list %q: %v", word, got.Features)
		}
	}
	// A canvas command line, and an answer to a comment through it, need canvas-core.
	for _, word := range []string{api.FeatureOrgCanvasCommand, api.FeatureOrgCanvasReply, api.FeatureOrgCanvasApplyChecked, api.FeatureOrgCanvasApplyCheckedSigned} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a server without canvas-core listed %q", word)
		}
	}
	org.h.config.Canvas = canvasrpc.New("canvas", org.st.CanvasRoot())
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range []string{api.FeatureOrgCanvasCommand, api.FeatureOrgCanvasReply, api.FeatureOrgCanvasApplyChecked, api.FeatureOrgCanvasApplyCheckedSigned} {
		if !slices.Contains(got.Features, word) {
			t.Errorf("a server with canvas-core did not list %q: %v", word, got.Features)
		}
	}

	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, 200, &got)
	for _, word := range []string{api.FeatureOrgActivity, api.FeatureInboxMarks, api.FeatureOrgProfileAppearance, api.FeatureOrgCanvasCommand, api.FeatureOrgCanvasReply, api.FeatureOrgCanvasApplyChecked, api.FeatureOrgCanvasApplyCheckedSigned} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a Factory on one computer listed %q: %v", word, got.Features)
		}
	}
}

func TestAnOrganizationListsTaskCodingChatOnlyWithTheProjectAgent(t *testing.T) {
	o := newWSOrg(t)
	var got api.Features
	o.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	if slices.Contains(got.Features, api.FeatureOrgTaskChat) {
		t.Fatal("a server without the project agent listed task chats")
	}
	var turns []AgentTurn
	o.driverMode(t, spaceRunner(0, &turns))
	o.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	if !slices.Contains(got.Features, api.FeatureOrgTaskChat) {
		t.Fatalf("a server with the project agent did not list task chats: %v", got.Features)
	}
}

// WHO PAYS FOR A CHAT AND THE PROJECT A HOSTED CHAT IS FILED IN ARE LISTED
// TOO, by the engine's hello words. The payer is any organization's; a chat
// is filed in a project only where chats run on the organization's server.
func TestAnOrganizationListsItsChatPayerAndHostedProjectWords(t *testing.T) {
	plain := newWSOrg(t)
	var got api.Features
	plain.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	if !slices.Contains(got.Features, api.FeatureOrgChatPayer) {
		t.Errorf("an organization did not list %q: %v", api.FeatureOrgChatPayer, got.Features)
	}
	for _, word := range []string{api.FeatureOrgCodingChatProject, api.FeatureOrgHostedFirstTurnPlace, api.FeatureOrgHostedCreateKey} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a server that runs no chats listed %q", word)
		}
	}
	hosted := newHostedRig(t)
	got = api.Features{}
	hosted.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range []string{api.FeatureOrgChatPayer, api.FeatureOrgCodingChatProject, api.FeatureOrgHostedFirstTurnPlace, api.FeatureOrgHostedCreateKey} {
		if !slices.Contains(got.Features, word) {
			t.Errorf("a server that runs chats did not list %q: %v", word, got.Features)
		}
	}
	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, 200, &got)
	for _, word := range []string{api.FeatureOrgChatPayer, api.FeatureOrgCodingChatProject} {
		if slices.Contains(got.Features, word) {
			t.Errorf("a Factory on one computer listed %q: %v", word, got.Features)
		}
	}
}

// THE FACTORY LEDGER IS LISTED WHERE ITS ROUTES ARE MOUNTED, by the engine's
// hello word for the three reads: the Factory's model door turns them on, so
// a server without the door answers them 404 and does not say the word.
func TestAnOrganizationListsItsFactoryLedgerWordOnlyWithTheModelDoor(t *testing.T) {
	plain := newWSOrg(t)
	var got api.Features
	plain.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	if slices.Contains(got.Features, api.FeatureOrgFactorySpend) {
		t.Errorf("a server without the Factory model door listed %q", api.FeatureOrgFactorySpend)
	}
	plain.do(t, "abir", http.MethodGet, api.FactorySpendPath, -1, nil, 404, nil)

	rg := newFactoryRig(t)
	w := rg.send(rg.tokens["abir"], http.MethodGet, "/v1/features", nil)
	got = api.Features{}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("features = %d %s", w.Code, w.Body)
	}
	if !slices.Contains(got.Features, api.FeatureOrgFactorySpend) {
		t.Errorf("a server with the Factory model door did not list %q: %v", api.FeatureOrgFactorySpend, got.Features)
	}
	if w := rg.send(rg.tokens["abir"], http.MethodGet, api.FactorySpendPath, nil); w.Code != http.StatusOK {
		t.Errorf("the ledger read on that server = %d %s", w.Code, w.Body)
	}
}

// WHAT A PROJECT'S PAGES LET EACH ROLE DO IS LISTED by the engine's hello
// words, so a client attached to an older server offers none of it: talking
// on a page with the comment verb, a rename that takes manage, a
// commenter's suggested edit, and a page's format gate. A Factory on one
// person's computer keeps no organization projects and lists none of them.
func TestAnOrganizationListsWhatItsPagesLetEachRoleDo(t *testing.T) {
	words := []string{api.FeatureOrgPageCommentVerb, api.FeatureOrgRenameManage, api.FeatureOrgPageSuggestComment, api.FeatureOrgPageFormat}
	org := newWSOrg(t)
	var got api.Features
	org.do(t, "abir", http.MethodGet, "/v1/features", -1, nil, 200, &got)
	for _, word := range words {
		if !slices.Contains(got.Features, word) {
			t.Errorf("an organization did not list %q: %v", word, got.Features)
		}
	}
	solo := peopleV2Setup(t, api.FactorySolo)
	got = api.Features{}
	solo.request(t, http.MethodGet, "/v1/features", "operator-secret", nil, 200, &got)
	for _, word := range words {
		if slices.Contains(got.Features, word) {
			t.Errorf("a Factory on one computer listed %q: %v", word, got.Features)
		}
	}
}

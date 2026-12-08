package serve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// hostedProjectReads is what every door says about the project a hosted chat
// is in, as who reads them: the chat's own project read, its row in the hosted
// list (own or shared), its resource's parent, and whether the project's chat
// list carries it.
type hostedProjectReads struct {
	Link, Row, Parent string
	Listed            bool
}

func readHostedProject(t *testing.T, rg *hostedRig, who, chat, project string) hostedProjectReads {
	t.Helper()
	var got hostedProjectReads
	var link struct{ Project string }
	rg.do(t, who, http.MethodGet, hostedSessionsPath+"/"+chat+"/project", -1, nil, http.StatusOK, &link)
	got.Link = link.Project
	var list struct {
		Sessions, Shared []struct{ ID, Workstream string }
	}
	rg.do(t, who, http.MethodGet, hostedSessionsPath, -1, nil, http.StatusOK, &list)
	for _, row := range append(list.Sessions, list.Shared...) {
		if row.ID == chat {
			got.Row = row.Workstream
		}
	}
	var res struct{ Parent *struct{ Kind, ID string } }
	rg.do(t, who, http.MethodGet, "/v1/resources/session/"+chat, -1, nil, http.StatusOK, &res)
	if res.Parent != nil {
		if res.Parent.Kind != ItemWorkstream {
			t.Fatalf("the chat's parent is a %s", res.Parent.Kind)
		}
		got.Parent = res.Parent.ID
	}
	if project != "" {
		var chats struct{ Coding []struct{ ID string } }
		rg.do(t, who, http.MethodGet, "/v1/workstreams/"+project+"/chats", -1, nil, http.StatusOK, &chats)
		for _, row := range chats.Coding {
			got.Listed = got.Listed || row.ID == chat
		}
	}
	return got
}

func hostedRowParent(t *testing.T, rg *hostedRig, chat string) acl.Resource {
	t.Helper()
	row, found, err := rg.st.Resource(store.SessionKind, chat)
	if err != nil || !found || !hostedRegistration(row) {
		t.Fatalf("the chat's registration: %+v, %v, %v", row, found, err)
	}
	return row.Parent
}

// THE PROJECT A HOSTED CHAT IS IN IS ONE RECORD. Filing it through its own
// project route, moving it through the resource route and starting it in a
// project all write the same link, so every read agrees after any of them,
// and the chat's registry row never takes a parent.
func TestAHostedChatsProjectIsOneRecordBehindEveryDoor(t *testing.T) {
	rg := newHostedRig(t)
	first := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout"}).ID
	second := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Billing"}).ID
	chat := rg.create(t, "santosh")
	filePath := hostedSessionsPath + "/" + chat + "/project"
	movePath := "/v1/resources/session/" + chat + "/move"
	everywhere := func(project string) hostedProjectReads {
		return hostedProjectReads{Link: project, Row: project, Parent: project, Listed: project != ""}
	}
	check := func(when, project string) {
		t.Helper()
		ask := project
		if ask == "" {
			ask = first
		}
		if got, want := readHostedProject(t, rg, "santosh", chat, ask), everywhere(project); got != want {
			t.Fatalf("%s: the doors read %+v, want %+v", when, got, want)
		}
		if parent := hostedRowParent(t, rg, chat); parent != (acl.Resource{}) {
			t.Fatalf("%s: the chat's registry row took a parent: %+v", when, parent)
		}
	}
	check("a new chat", "")

	rg.do(t, "santosh", http.MethodPost, filePath, -1, map[string]string{"project": first}, http.StatusOK, nil)
	check("filed through its project route", first)

	var moved api.ResourceMoved
	rg.do(t, "santosh", http.MethodPost, movePath, -1, map[string]string{"to": second}, http.StatusOK, &moved)
	if moved.Resource.Parent == nil || moved.Resource.Parent.ID != second || len(moved.Dropped) != 0 {
		t.Fatalf("the move answered %+v", moved)
	}
	check("moved through the resource route", second)
	if got := readHostedProject(t, rg, "santosh", chat, first); got.Listed {
		t.Fatal("the project it left still lists it")
	}

	rg.do(t, "santosh", http.MethodPost, filePath, -1, map[string]string{"project": ""}, http.StatusOK, nil)
	check("taken out of its project", "")

	started := rg.send("santosh", http.MethodPost, hostedSessionsPath+"?workstream="+first, nil, nil)
	if started.Code != http.StatusCreated || jsonField(started.Body.Bytes(), "workstream") != first {
		t.Fatalf("start in a project: %d %s", started.Code, started.Body)
	}
	chat = jsonField(started.Body.Bytes(), "id")
	check("started in a project", first)

	// A row's project goes only to a reader who can see that project.
	hostedGrant(t, rg, "santosh", chat, "mia", "view")
	if got := readHostedProject(t, rg, "mia", chat, ""); got != (hostedProjectReads{}) {
		t.Fatalf("someone who cannot see the project reads %+v", got)
	}
	contractWorkstreamShares(t, rg.wsOrg, first, "mia", "view")
	if got, want := readHostedProject(t, rg, "mia", chat, first), everywhere(first); got != want {
		t.Fatalf("someone the chat and the project are shared with reads %+v, want %+v", got, want)
	}
}

// ONE RULE DECIDES WHO MAY FILE, WHICHEVER DOOR ASKS: managing the chat and
// editing the project. Someone the chat is shared with in full files it
// through either route; someone who only views it is refused by both in the
// same words.
func TestWhoMayFileAHostedChatIsTheSameThroughBothDoors(t *testing.T) {
	rg := newHostedRig(t)
	project := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout"}).ID
	other := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Billing"}).ID
	shares := []factory.Share{{Kind: "person", ID: "abir", Role: "edit"}, {Kind: "person", ID: "mia", Role: "edit"}}
	for _, ws := range []string{project, other} {
		rg.do(t, "santosh", http.MethodPut, "/v1/workstreams/"+ws+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
	}
	chat := rg.create(t, "santosh")
	hostedGrant(t, rg, "santosh", chat, "abir", "full")
	hostedGrant(t, rg, "santosh", chat, "mia", "view")
	filePath := hostedSessionsPath + "/" + chat + "/project"
	movePath := "/v1/resources/session/" + chat + "/move"

	for name, call := range map[string]func(who, to string) (int, string){
		"the project route": func(who, to string) (int, string) {
			w := rg.send(who, http.MethodPost, filePath, map[string]string{"project": to}, nil)
			return w.Code, w.Body.String()
		},
		"the resource route": func(who, to string) (int, string) {
			w := rg.send(who, http.MethodPost, movePath, map[string]string{"to": to}, nil)
			return w.Code, w.Body.String()
		},
	} {
		if code, body := call("mia", project); code != http.StatusForbidden || errorOf(t, []byte(body)) != hostedFileManage {
			t.Fatalf("%s let a viewer of the chat file it: %d %s", name, code, body)
		}
		if code, body := call("abir", project); code != http.StatusOK {
			t.Fatalf("%s refused someone who holds the chat in full: %d %s", name, code, body)
		}
		if got := readHostedProject(t, rg, "santosh", chat, project); got.Link != project || got.Row != project {
			t.Fatalf("after %s the owner reads %+v", name, got)
		}
		if code, body := call("abir", other); code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, code, body)
		}
	}

	// The project's own rules are one check too: a project the caller only
	// views, a person's space and an archived project refuse both routes.
	viewOnly := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Read only"}).ID
	contractWorkstreamShares(t, rg.wsOrg, viewOnly, "abir", "view")
	if w := rg.send("abir", http.MethodPost, movePath, map[string]string{"to": viewOnly}, nil); w.Code != http.StatusForbidden || errorOf(t, w.Body.Bytes()) != hostedFileNoEdit {
		t.Fatalf("a move into a project the caller only views: %d %s", w.Code, w.Body)
	}
	if w := rg.send("abir", http.MethodPost, hostedSessionsPath+"?workstream="+viewOnly, nil, nil); w.Code != http.StatusForbidden || errorOf(t, w.Body.Bytes()) != hostedFileNoEdit {
		t.Fatalf("a start in a project the caller only views: %d %s", w.Code, w.Body)
	}
	space := myHostedSpace(t, rg, "santosh").Workstream.ID
	if w := rg.send("santosh", http.MethodPost, movePath, map[string]string{"to": space}, nil); w.Code != http.StatusUnprocessableEntity || errorOf(t, w.Body.Bytes()) != hostedFileSpace {
		t.Fatalf("a move into a person's own space: %d %s", w.Code, w.Body)
	}
	// Filing is a person's act: a bot that holds the chat in full is refused
	// by every door that would file it, and may read where it is filed.
	bot := rg.contractBot(t, "santosh", "Full bot", "full").Token
	for name, w := range map[string]*httptest.ResponseRecorder{
		"the project route":    rg.botDo(t, bot, http.MethodPost, filePath, -1, map[string]string{"project": project}, http.StatusForbidden, nil),
		"the resource route":   rg.botDo(t, bot, http.MethodPost, movePath, -1, map[string]string{"to": project}, http.StatusForbidden, nil),
		"a start in a project": rg.botDo(t, bot, http.MethodPost, hostedSessionsPath+"?workstream="+project, -1, nil, http.StatusForbidden, nil),
	} {
		if errorOf(t, w.Body.Bytes()) != botRouteRefused {
			t.Fatalf("a bot through %s read %s", name, w.Body)
		}
	}
	rg.botDo(t, bot, http.MethodGet, filePath, -1, nil, http.StatusOK, nil)
	if got := readHostedProject(t, rg, "santosh", chat, other); got.Link != other {
		t.Fatalf("a refused filing moved the chat: %+v", got)
	}
}

// FILING CHANGES WHERE A CHAT IS LISTED AND NOTHING ELSE, through its project
// route as through a move: the project's people do not reach the chat, the
// chat's own share stays, and its model calls stay on its owner's monthly
// limit and off the project's.
func TestFilingAHostedChatKeepsItsAudienceAndItsPayer(t *testing.T) {
	rg := newMeteredRig(t, 0, func(ctx context.Context, _, model string) (*ai.Response, error) {
		return meteredAnswer(ctx, model, "answer", 0.05), nil
	})
	project := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout"}).ID
	contractWorkstreamShares(t, rg.wsOrg, project, "mia", "edit")
	chat := rg.create(t, "santosh")
	hostedGrant(t, rg, "santosh", chat, "abir", "view")
	charge := func() {
		t.Helper()
		if w := callHostedModel(rg, chat, testHostedBody); w.Code != http.StatusOK {
			t.Fatalf("model: %d %s", w.Code, w.Body)
		}
	}
	charge()
	rg.do(t, "santosh", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": project}, http.StatusOK, nil)
	charge()

	if w := rg.send("mia", http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("editing the project opened the chat filed in it: %d %s", w.Code, w.Body)
	}
	if w := rg.send("abir", http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("the chat's own share did not survive filing: %d %s", w.Code, w.Body)
	}
	var grants api.ResourceGrants
	rg.do(t, "santosh", http.MethodGet, "/v1/resources/session/"+chat+"/grants", -1, nil, http.StatusOK, &grants)
	for _, g := range grants.Grants {
		if g.Source == "inherited" || g.Subject.ID == "mia" {
			t.Fatalf("the chat took a grant from its project: %+v", g)
		}
	}
	space := myHostedSpace(t, rg, "santosh").Workstream.ID
	if rows := hostedSpendRows(t, rg, space); len(rows) != 2 || rows[0].Chat != "hosted:"+chat || rows[1].Chat != "hosted:"+chat {
		t.Fatalf("both charges belong on the owner's monthly limit: %+v", rows)
	}
	if rows := hostedSpendRows(t, rg, project); len(rows) != 0 {
		t.Fatalf("the project was charged for a chat filed in it: %+v", rows)
	}
}

// A PROJECT THAT IS REMOVED TAKES NO CHAT WITH IT. A hosted chat filed there
// keeps its registration and its shares, and every door then says it is in no
// project. (A registry parent would have been deleted with the project.)
func TestRemovingAProjectKeepsTheHostedChatsFiledInIt(t *testing.T) {
	rg := newHostedRig(t)
	project := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout"}).ID
	chat := rg.create(t, "santosh")
	hostedGrant(t, rg, "santosh", chat, "abir", "view")
	rg.do(t, "santosh", http.MethodPost, "/v1/resources/session/"+chat+"/move", -1, map[string]string{"to": project}, http.StatusOK, nil)

	rg.do(t, "owner", http.MethodDelete, "/v1/workstreams/"+project+"?purge=1", -1, nil, http.StatusNoContent, nil)

	if got := readHostedProject(t, rg, "santosh", chat, ""); got != (hostedProjectReads{}) {
		t.Fatalf("after its project is gone the owner reads %+v", got)
	}
	if w := rg.send("abir", http.MethodGet, hostedSessionsPath+"/"+chat, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("the chat's share went with the project: %d %s", w.Code, w.Body)
	}
	again := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout again"}).ID
	rg.do(t, "santosh", http.MethodPost, hostedSessionsPath+"/"+chat+"/project", -1, map[string]string{"project": again}, http.StatusOK, nil)
	if got := readHostedProject(t, rg, "santosh", chat, again); got.Link != again || !got.Listed {
		t.Fatalf("filed again, the owner reads %+v", got)
	}
}

// A CHAT AN EARLIER BUILD PLACED BY ITS REGISTRY PARENT IS ADOPTED AS A LINK
// when the server starts: the link takes the project, the parent is cleared,
// and a chat that already has a link keeps the link.
func TestAnOlderRegistryPlacementBecomesTheLink(t *testing.T) {
	rg := newHostedRig(t)
	placed := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Checkout"}).ID
	linked := rg.wsOrg.create(t, "santosh", api.WorkstreamNew{Name: "Billing"}).ID
	older, both := rg.create(t, "santosh"), rg.create(t, "santosh")
	hostedGrant(t, rg, "santosh", older, "abir", "view")
	if _, err := rg.st.SetHostedProject(both, linked); err != nil {
		t.Fatal(err)
	}
	for _, chat := range []string{older, both} {
		row, _, err := rg.st.Resource(store.SessionKind, chat)
		if err != nil {
			t.Fatal(err)
		}
		row.Parent = acl.Resource{Kind: ItemWorkstream, ID: placed}
		if err := rg.st.WithResourceMove(func(move store.ResourceMove) error {
			_, err := move.MoveResource(row, false)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Before it is adopted the chat is still a hosted chat and takes nothing
	// from the parent: the project's people do not reach it.
	contractWorkstreamShares(t, rg.wsOrg, placed, "mia", "edit")
	if w := rg.send("mia", http.MethodGet, hostedSessionsPath+"/"+older, nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("a registry parent opened the chat to the project's people: %d %s", w.Code, w.Body)
	}

	rg.h.adoptHostedPlacements()

	for chat, project := range map[string]string{older: placed, both: linked} {
		if parent := hostedRowParent(t, rg, chat); parent != (acl.Resource{}) {
			t.Fatalf("chat %s kept its registry parent: %+v", chat, parent)
		}
		if got := readHostedProject(t, rg, "santosh", chat, project); got.Link != project || got.Row != project || got.Parent != project || !got.Listed {
			t.Fatalf("chat %s reads %+v, want %s everywhere", chat, got, project)
		}
	}
	if w := rg.send("abir", http.MethodGet, hostedSessionsPath+"/"+older, nil, nil); w.Code != http.StatusOK {
		t.Fatalf("adopting the placement dropped the chat's share: %d %s", w.Code, w.Body)
	}
}

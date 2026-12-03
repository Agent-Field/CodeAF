package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// A CODING CHAT IS FILED IN A PROJECT AS A LINK. Filing asks what starting a
// project chat there asks, plus managing the chat; the chat keeps its own
// access, so the project's list shows it only to those who may view the chat.
func TestHostedChatFiledInAProjectIsALinkUnderBothRules(t *testing.T) {
	rg := newHostedRig(t)
	project := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Checkout"})
	hidden := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Quiet work"})
	shares := []factory.Share{{Kind: "person", ID: "mia", Role: "view"}}
	rg.do(t, "abir", http.MethodPut, "/v1/workstreams/"+project.ID+"/shares", -1, api.WorkstreamSharesPut{Shares: &shares}, http.StatusOK, nil)
	chat := rg.create(t, "abir")
	rg.host.setTitle(chat, "Fix the cart total")
	filePath := hostedSessionsPath + "/" + chat + "/project"

	type link struct{ ID, Project string }
	type codingRow struct{ ID, Title, Owner string }
	coding := func(who string) []codingRow {
		t.Helper()
		var out struct{ Coding []codingRow }
		rg.do(t, who, http.MethodGet, "/v1/workstreams/"+project.ID+"/chats", -1, nil, http.StatusOK, &out)
		return out.Coding
	}

	t.Run("the owner with edit files it and the project lists it", func(t *testing.T) {
		var got link
		rg.do(t, "abir", http.MethodPost, filePath, -1, map[string]string{"project": project.ID}, http.StatusOK, &got)
		if got != (link{chat, project.ID}) {
			t.Fatalf("filed = %+v", got)
		}
		rg.do(t, "abir", http.MethodGet, filePath, -1, nil, http.StatusOK, &got)
		if got != (link{chat, project.ID}) {
			t.Fatalf("read back = %+v", got)
		}
		if rows := coding("abir"); len(rows) != 1 || rows[0] != (codingRow{chat, "Fix the cart total", "abir"}) {
			t.Fatalf("the owner's coding rows = %+v", rows)
		}
		row, _, err := rg.st.Resource(store.SessionKind, chat)
		if err != nil || !hostedRegistration(row) {
			t.Fatalf("filing changed the chat's own registration: %+v, %v", row, err)
		}
	})

	t.Run("a project member who cannot view the chat does not see it", func(t *testing.T) {
		if rows := coding("mia"); len(rows) != 0 {
			t.Fatalf("mia sees %+v", rows)
		}
		hostedGrant(t, rg, "abir", chat, "mia", "view")
		if rows := coding("mia"); len(rows) != 1 || rows[0].ID != chat {
			t.Fatalf("after a view share mia sees %+v", rows)
		}
	})

	t.Run("someone who does not manage the chat cannot file it", func(t *testing.T) {
		w := rg.send("mia", http.MethodPost, filePath, map[string]string{"project": ""}, nil)
		if w.Code != http.StatusForbidden || errorOf(t, w.Body.Bytes()) != hostedFileManage {
			t.Fatalf("unfile by a viewer = %d %s", w.Code, w.Body)
		}
		other := rg.create(t, "abir")
		w = rg.send("mia", http.MethodPost, hostedSessionsPath+"/"+other+"/project", map[string]string{"project": project.ID}, nil)
		if w.Code != http.StatusNotFound || w.Body.String() != hostNoSuchChat {
			t.Fatalf("filing a chat mia cannot see = %d %s", w.Code, w.Body)
		}
	})

	t.Run("filing needs edit on the project, and an unseen project is not there", func(t *testing.T) {
		own := rg.create(t, "mia")
		ownPath := hostedSessionsPath + "/" + own + "/project"
		w := rg.send("mia", http.MethodPost, ownPath, map[string]string{"project": project.ID}, nil)
		if w.Code != http.StatusForbidden || errorOf(t, w.Body.Bytes()) != hostedFileNoEdit {
			t.Fatalf("filing into a view-only project = %d %s", w.Code, w.Body)
		}
		w = rg.send("mia", http.MethodPost, ownPath, map[string]string{"project": hidden.ID}, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("filing into a project mia cannot see = %d %s", w.Code, w.Body)
		}
		var got link
		rg.do(t, "mia", http.MethodGet, ownPath, -1, nil, http.StatusOK, &got)
		if got != (link{own, ""}) {
			t.Fatalf("a refused filing left %+v", got)
		}
	})

	t.Run("an archived project and a person's space are not filing targets", func(t *testing.T) {
		archived := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Old work"})
		space := rg.wsOrg.create(t, "abir", api.WorkstreamNew{Name: "Own space"})
		at := rg.now
		if _, err := rg.st.EditWorkstreams(func(all factory.OrgWorkstreams) ([]string, error) {
			a, sp := all[archived.ID], all[space.ID]
			a.ArchivedAt, sp.Space = &at, true
			all[archived.ID], all[space.ID] = a, sp
			return []string{archived.ID, space.ID}, nil
		}); err != nil {
			t.Fatal(err)
		}
		for target, want := range map[string]int{archived.ID: http.StatusConflict, space.ID: http.StatusUnprocessableEntity} {
			if w := rg.send("abir", http.MethodPost, filePath, map[string]string{"project": target}, nil); w.Code != want {
				t.Fatalf("filing into %s = %d %s, want %d", target, w.Code, w.Body, want)
			}
		}
		var got link
		rg.do(t, "abir", http.MethodGet, filePath, -1, nil, http.StatusOK, &got)
		if got != (link{chat, project.ID}) {
			t.Fatalf("a refused filing moved the link to %+v", got)
		}
	})

	t.Run("unfiling takes it off the project's list", func(t *testing.T) {
		var got link
		rg.do(t, "abir", http.MethodPost, filePath, -1, map[string]string{"project": ""}, http.StatusOK, &got)
		if got != (link{chat, ""}) {
			t.Fatalf("unfiled = %+v", got)
		}
		if rows := coding("abir"); len(rows) != 0 {
			t.Fatalf("after unfiling the owner sees %+v", rows)
		}
	})

	t.Run("deleting the chat drops its link", func(t *testing.T) {
		rg.do(t, "abir", http.MethodPost, filePath, -1, map[string]string{"project": project.ID}, http.StatusOK, nil)
		rg.do(t, "abir", http.MethodDelete, hostedSessionsPath+"/"+chat, -1, nil, http.StatusNoContent, nil)
		if links, err := rg.st.HostedProjects(); err != nil || links[chat] != "" {
			t.Fatalf("links after delete = %+v, %v", links, err)
		}
		if rows := coding("abir"); len(rows) != 0 {
			t.Fatalf("after delete the owner sees %+v", rows)
		}
	})
}

package serve

import (
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestOrganizeLinksOnlyAfterConfirmationWithoutMovingTheChat(t *testing.T) {
	o := newWSOrg(t)
	source := contractSpace(t, o, "santosh")
	project := o.create(t, "santosh", api.WorkstreamNew{Name: "Private review", Private: true})
	shared := o.create(t, "santosh", api.WorkstreamNew{Name: "Shared review", Owner: &api.WorkstreamOwner{Kind: "team", ID: "tm_growth"}})
	chat := contractChat(t, o, source, "")
	var output factory.WorkstreamFile
	o.do(t, "santosh", "POST", "/v1/workstreams/"+source+"/files", -1, api.FileNew{
		Kind: factory.FileLink, Name: "Output", URL: "https://example.com", FromChat: chat.ID,
	}, 201, &output)
	scope := map[string]any{"source": source, "project": shared.ID, "chat": chat.ID, "files": []string{output.ID}}
	o.do(t, "santosh", "POST", "/v1/organize/preview", -1, scope, 403, nil)
	scope["project"] = project.ID
	var preview struct {
		Approval string
		Revision int
		Items    []struct {
			ID       string
			Revision int
		}
	}
	o.do(t, "santosh", "POST", "/v1/organize/preview", -1, scope, 200, &preview)
	if preview.Approval == "" || len(preview.Items) != 1 || preview.Items[0].ID != output.ID || preview.Items[0].Revision != output.Rev {
		t.Fatalf("unusable proposal: %+v", preview)
	}
	apply := map[string]any{"approval": preview.Approval, "confirmed": false}
	o.do(t, "santosh", "POST", "/v1/organize/apply", preview.Revision, apply, 422, nil)
	apply["confirmed"] = true
	o.do(t, "santosh", "POST", "/v1/organize/apply", preview.Revision+1, apply, 409, nil)
	o.do(t, "mia", "POST", "/v1/organize/apply", preview.Revision, apply, 404, nil)
	o.do(t, "santosh", "POST", "/v1/organize/apply", preview.Revision, apply, 200, nil)
	o.do(t, "santosh", "POST", "/v1/organize/apply", preview.Revision, apply, 200, nil)
	files, err := o.st.WorkstreamFiles(project.ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("links: %+v %v", files, err)
	}
	for _, link := range files {
		if link.Target == nil || link.Target.File != output.ID || link.Target.WS != source || link.FromChat != "" {
			t.Fatalf("unexpected link: %+v", link)
		}
	}
	o.do(t, "santosh", "GET", "/v1/resources/chat/"+chat.ID+"/transcript", -1, nil, 200, nil)
}

package serve

import (
	"context"
	"slices"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestProjectTemplateRequiresCurrentPreviewAndActivationApproval(t *testing.T) {
	o, path := taskOrg(t, "view")
	o.serverMode(t, func(context.Context, AgentTurn) (AgentTurnEnd, error) { return AgentTurnEnd{}, nil })
	url := path + "/templates/weekly"
	spec := map[string]any{
		"name": "Weekly work", "headings": []string{"Backlog", "Ready"},
		"orders": []map[string]any{{"title": "Review", "when": "every 24h", "does": "Review open items"}},
	}
	o.do(t, "mia", "GET", path+"/templates", -1, nil, 404, nil)
	o.do(t, "abir", "PUT", url, 0, spec, 403, nil)
	o.do(t, "santosh", "PUT", url, 0, spec, 200, nil)
	o.do(t, "abir", "GET", path+"/templates", -1, nil, 200, nil)
	o.do(t, "santosh", "PUT", url, 0, spec, 412, nil)
	input := map[string]any{"name": "New project", "owner": api.WorkstreamOwner{Kind: "person", ID: "santosh"}, "preview": true, "activate": true}
	var preview struct {
		PreviewID string `json:"preview_id"`
	}
	o.do(t, "santosh", "POST", url+"/apply", 1, input, 200, &preview)
	if preview.PreviewID == "" {
		t.Fatal("missing preview ID")
	}
	delete(input, "preview")
	input["preview_id"] = preview.PreviewID
	o.do(t, "santosh", "POST", url+"/apply", 1, input, 409, nil)
	o.do(t, "santosh", "PUT", url, 1, spec, 200, nil)
	input["approve_activation"] = true
	o.do(t, "santosh", "POST", url+"/apply", 1, input, 412, nil)
	input["preview"] = true
	delete(input, "preview_id")
	delete(input, "approve_activation")
	o.do(t, "santosh", "POST", url+"/apply", 2, input, 200, &preview)
	delete(input, "preview")
	input["preview_id"], input["approve_activation"] = preview.PreviewID, true
	var result struct{ Project api.Workstream }
	o.do(t, "santosh", "POST", url+"/apply", 2, input, 201, &result)
	o.do(t, "santosh", "POST", url+"/apply", 2, input, 409, nil)
	if result.Project.ID == "" || result.Project.Owner.ID != "santosh" || !slices.Equal(result.Project.TaskHeadings, []string{"Backlog", "Ready"}) {
		t.Fatalf("project = %+v", result.Project)
	}
	var orders api.WorkstreamOrders
	o.do(t, "santosh", "GET", "/v1/workstreams/"+result.Project.ID+"/orders", -1, nil, 200, &orders)
	if len(orders.Orders) != 1 || !orders.Orders[0].On || orders.Orders[0].Trust != "asks_first" {
		t.Fatalf("orders = %+v", orders.Orders)
	}
}

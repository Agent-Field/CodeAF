package serve

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func TestLibraryQuestionIsSharedExplicitlyAndOnlyAuthorOrOperatorCanClose(t *testing.T) {
	o := newWSOrg(t)
	const path = "/v1/library/questions"
	var list struct {
		Questions []struct {
			Question string `json:"question"`
			By       string `json:"by"`
		} `json:"questions"`
	}
	o.do(t, "mia", "GET", path, -1, nil, 200, &list)
	if len(list.Questions) != 0 {
		t.Fatalf("new Library log = %+v", list)
	}
	var row struct{ ID, By string }
	body := json.RawMessage(`{"question":"Who owns the deployment checklist?"}`)
	o.do(t, "santosh", "POST", path, -1, body, 201, &row)
	if row.ID == "" || row.By != "santosh" {
		t.Fatalf("saved question = %+v", row)
	}
	var retry struct{ ID string }
	o.do(t, "santosh", "POST", path, -1, body, 201, &retry)
	if retry.ID != row.ID {
		t.Fatalf("same question saved twice: %q != %q", retry.ID, row.ID)
	}
	restartAccessOrg(t, o)
	o.do(t, "mia", "GET", path+"?query=deployment", -1, nil, 200, &list)
	if len(list.Questions) != 1 || list.Questions[0].By != "santosh" || list.Questions[0].Question != "Who owns the deployment checklist?" {
		t.Fatalf("teammate's unanswered questions = %+v", list)
	}
	o.do(t, "mia", "DELETE", path+"/"+row.ID, -1, nil, 403, nil)
	o.do(t, "santosh", "DELETE", path+"/"+row.ID, -1, nil, 204, nil)
	o.do(t, "mia", "GET", path, -1, nil, 200, &list)
	if len(list.Questions) != 0 {
		t.Fatalf("closed question still listed: %+v", list)
	}
}

func TestLibraryQuestionListFitsTheWireWithEscapedText(t *testing.T) {
	o := newWSOrg(t)
	const path = "/v1/library/questions"
	for i := range 51 {
		o.do(t, "mia", "POST", path, -1, factory.OrgLibraryQuestionNew{Question: strconv.Itoa(i) + strings.Repeat("<", 3990)}, 201, nil)
	}
	var got struct {
		Questions []json.RawMessage
		Truncated bool
	}
	o.do(t, "mia", "GET", path, -1, nil, 200, &got)
	raw, err := json.Marshal(got)
	if err != nil || !got.Truncated || len(got.Questions) == 0 || len(raw) >= 1<<20 {
		t.Fatalf("questions=%d truncated=%v wire=%d (%v)", len(got.Questions), got.Truncated, len(raw), err)
	}
}

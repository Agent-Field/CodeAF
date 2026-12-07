package serve

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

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

// THE RECENT QUESTIONS READ SAYS HOW MANY WERE ASKED TODAY AND PAGES THE REST:
// "23 today", "Show 41 earlier". A question whose asker is no longer someone
// the viewer can see in People is not listed or counted.
func TestLibraryQuestionsCountTodayAndPageEarlier(t *testing.T) {
	o := newWSOrg(t)
	const path = "/v1/library/questions"
	today := o.now
	yesterday := today.Add(-24 * time.Hour)
	err := o.h.config.Store.EditOrgLibraryQuestions(func(rows map[string]factory.OrgLibraryQuestion) error {
		for i := range 5 {
			at := today.Add(-time.Duration(i) * time.Minute)
			if i >= 3 {
				at = yesterday.Add(-time.Duration(i) * time.Minute)
			}
			id := "lq_" + strconv.Itoa(i)
			rows[id] = factory.OrgLibraryQuestion{ID: id, Question: "Q" + strconv.Itoa(i), By: "santosh", AskedAt: at.UTC()}
		}
		rows["lq_gone"] = factory.OrgLibraryQuestion{ID: "lq_gone", Question: "From someone who left", By: "nobody-here", AskedAt: today.UTC()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var first factory.OrgLibraryQuestions
	o.do(t, "mia", "GET", path+"?timezone=UTC&limit=2", -1, nil, 200, &first)
	if len(first.Questions) != 2 || first.Questions[0].ID != "lq_0" || first.Questions[1].ID != "lq_1" ||
		first.Total != 5 || first.Today != 3 || first.Earlier != 3 || first.Next == "" {
		t.Fatalf("first page = %+v", first)
	}
	var second factory.OrgLibraryQuestions
	o.do(t, "mia", "GET", path+"?timezone=UTC&limit=2&before="+url.QueryEscape(first.Next), -1, nil, 200, &second)
	if len(second.Questions) != 2 || second.Questions[0].ID != "lq_2" || second.Questions[1].ID != "lq_3" || second.Earlier != 1 || second.Total != 5 {
		t.Fatalf("second page = %+v", second)
	}
	var last factory.OrgLibraryQuestions
	o.do(t, "mia", "GET", path+"?timezone=UTC&limit=2&before="+url.QueryEscape(second.Next), -1, nil, 200, &last)
	if len(last.Questions) != 1 || last.Questions[0].ID != "lq_4" || last.Earlier != 0 || last.Next != "" {
		t.Fatalf("last page = %+v", last)
	}
	o.do(t, "mia", "GET", path+"?timezone=Nowhere/City", -1, nil, 422, nil)
	o.do(t, "mia", "GET", path+"?before=junk", -1, nil, 422, nil)
	o.do(t, "mia", "GET", path+"?limit=0", -1, nil, 422, nil)
}

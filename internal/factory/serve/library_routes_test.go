package serve

import (
	"net/http"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

func TestFactoryRouterServesLibraryReviewAndQuestionClose(t *testing.T) {
	o := newWSOrg(t)
	o.do(t, "owner", http.MethodPost, "/v1/library/lb_missing/review", -1,
		api.OrgLibraryReview{Decision: "invalid"}, http.StatusUnprocessableEntity, nil)

	const questions = "/v1/library/questions"
	var question struct{ ID string }
	o.do(t, "santosh", http.MethodPost, questions, -1,
		map[string]string{"question": "Who owns the deployment checklist?"}, http.StatusCreated, &question)
	o.do(t, "santosh", http.MethodDelete, questions+"/"+question.ID, -1, nil, http.StatusNoContent, nil)
}

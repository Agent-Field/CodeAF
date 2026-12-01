package appwire

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgLibraryQuestions = "org.library.questions"

type orgLibraryQuestionSearch struct {
	OrgConn
	Query string `json:"query,omitempty"`
}

type orgLibraryQuestionPublish struct {
	OrgConn
	factory.OrgLibraryQuestionNew
}

type orgLibraryQuestionClose struct {
	OrgConn
	ID string `json:"id"`
}

const orgLibraryQuestionsPath = "/v1/library/questions"

func init() {
	methods[FeatureOrgLibraryQuestions] = orgMethod[orgLibraryQuestionSearch, factory.OrgLibraryQuestions](FeatureOrgLibraryQuestions, func(p orgLibraryQuestionSearch) (OrgRequest, error) {
		path := orgLibraryQuestionsPath
		if query := strings.TrimSpace(p.Query); query != "" {
			path += "?query=" + url.QueryEscape(query)
		}
		return OrgRequest{Method: http.MethodGet, Path: path}, nil
	})
	const publish = "org.library.questions.publish"
	methods[publish] = orgMethod[orgLibraryQuestionPublish, factory.OrgLibraryQuestionView](publish, func(p orgLibraryQuestionPublish) (OrgRequest, error) {
		return OrgRequest{Method: http.MethodPost, Path: orgLibraryQuestionsPath, Body: p.OrgLibraryQuestionNew}, nil
	})
	const closeQuestion = "org.library.questions.close"
	methods[closeQuestion] = orgMethod[orgLibraryQuestionClose, Empty](closeQuestion, func(p orgLibraryQuestionClose) (OrgRequest, error) {
		id, err := orgSegment("question", p.ID)
		return OrgRequest{Method: http.MethodDelete, Path: orgLibraryQuestionsPath + "/" + url.PathEscape(id)}, err
	})
}

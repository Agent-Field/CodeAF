package appwire

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

const FeatureOrgLibraryQuestions = "org.library.questions"

type orgLibraryQuestionSearch struct {
	OrgConn
	Query string `json:"query,omitempty"`
	// Timezone is where "today" is counted (UTC when empty); Before is the
	// last page's next; Limit is 1 to 50 (50 when 0).
	Timezone string `json:"timezone,omitempty"`
	Before   string `json:"before,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	// SimilarTo lists the questions that share words with this one, most
	// shared first; it takes neither query nor before. Hello feature
	// org.library.questions_similar.
	SimilarTo string `json:"similar_to,omitempty"`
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
		v := url.Values{}
		if query := strings.TrimSpace(p.Query); query != "" {
			v.Set("query", query)
		}
		if p.Timezone != "" {
			v.Set("timezone", p.Timezone)
		}
		if p.Before != "" {
			v.Set("before", p.Before)
		}
		if p.Limit != 0 {
			v.Set("limit", strconv.Itoa(p.Limit))
		}
		if similar := strings.TrimSpace(p.SimilarTo); similar != "" {
			v.Set("similar_to", similar)
		}
		path := orgLibraryQuestionsPath
		if len(v) > 0 {
			path += "?" + v.Encode()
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

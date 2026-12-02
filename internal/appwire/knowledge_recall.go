package appwire

import (
	"context"
	"github.com/Agent-Field/codeaf/internal/knowledge"
	"net/http"
	"strings"
	"time"
)

const FeatureKnowledgeRecallEstimate = "knowledge.recall_estimate"
const FeatureOrgKnowledgeRecall = "org.library.recall"

// FeatureKnowledgeRecallRead names an engine whose recall answers (Personal
// and organization) carry read: the pages and sections actually sent.
const FeatureKnowledgeRecallRead = "knowledge.recall_read"

// FeatureKnowledgeRecallSpans names an engine whose recall citations carry
// spans into the answer.
const FeatureKnowledgeRecallSpans = "knowledge.recall_spans"

// FeatureKnowledgeRecallPagesRead: a recall answer carries pages_read, the
// distinct pages the model read, answered or abstained.
const FeatureKnowledgeRecallPagesRead = "knowledge.recall_pages_read"

type RecallScope = knowledge.RecallScope
type RecallRequest = knowledge.RecallRequest
type RecallApproval = knowledge.RecallApproval
type RecallEstimate = knowledge.RecallEstimate
type RecallResult = knowledge.RecallResult
type RecallCitation = knowledge.RecallCitation

type scopedKnowledgeRecall interface {
	KnowledgeRecallEstimate(RecallRequest) (RecallEstimate, error)
	KnowledgeRecallApproved(RecallApproval) (RecallResult, error)
}

func checkRecall(p *RecallRequest, space string) error {
	p.Question = strings.TrimSpace(p.Question)
	if p.Question == "" || len(p.Question) > 4000 || p.Scope.Space != space || len(p.Scope.Pages) == 0 || len(p.Scope.Pages) > 8 {
		return Errorf(CodeBadParams, "choose one to eight pages in the named Library and enter a question under 4000 bytes")
	}
	seen := map[string]bool{}
	for _, id := range p.Scope.Pages {
		if _, err := orgSegment("page", id); err != nil {
			return err
		}
		if seen[id] || strings.TrimSpace(id) != id {
			return Errorf(CodeBadParams, "choose distinct page ids")
		}
		seen[id] = true
	}
	return nil
}

type orgRecallEstimateParams struct {
	OrgConn
	RecallRequest
}
type orgRecallParams struct {
	OrgConn
	RecallApproval
}

func orgRecallCall[R any](e Engine, c OrgConn, path string, body any) (*R, error) {
	o, err := factoryOrgOf(e, FeatureOrgKnowledgeRecall)
	if err != nil {
		return nil, err
	}
	id, err := c.id()
	if err != nil {
		return nil, err
	}
	const timeout = 105 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var out R
	if err := o.FactoryOrgCall(ctx, id, OrgRequest{Method: http.MethodPost, Path: path, Body: body, Timeout: timeout}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func init() {
	methods["org.library.recall_estimate"] = typed(func(e Engine, p orgRecallEstimateParams) (*RecallEstimate, error) {
		if err := checkRecall(&p.RecallRequest, "organization"); err != nil {
			return nil, err
		}
		return orgRecallCall[RecallEstimate](e, p.OrgConn, "/v1/library/recall/estimate", p.RecallRequest)
	})
	methods[FeatureOrgKnowledgeRecall] = typed(func(e Engine, p orgRecallParams) (*RecallResult, error) {
		if err := checkRecall(&p.RecallRequest, "organization"); err != nil {
			return nil, err
		}
		if !p.Approve || p.Quote == "" || len(p.Quote) > 128 {
			return nil, Errorf(CodeBadParams, "approve a current Library recall estimate first")
		}
		return orgRecallCall[RecallResult](e, p.OrgConn, "/v1/library/recall", p.RecallApproval)
	})
	methods[FeatureKnowledgeRecallEstimate] = typed(func(e Engine, p RecallRequest) (*RecallEstimate, error) {
		r, ok := e.(scopedKnowledgeRecall)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve quoted Library recall")
		}
		if err := checkRecall(&p, "personal"); err != nil {
			return nil, err
		}
		out, err := r.KnowledgeRecallEstimate(p)
		return &out, err
	})
	methods["knowledge.recall"] = typed(func(e Engine, p RecallApproval) (*RecallResult, error) {
		r, ok := e.(scopedKnowledgeRecall)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve quoted Library recall")
		}
		if err := checkRecall(&p.RecallRequest, "personal"); err != nil {
			return nil, err
		}
		if !p.Approve || p.Quote == "" || len(p.Quote) > 128 {
			return nil, Errorf(CodeBadParams, "approve a current Library recall estimate first")
		}
		out, err := r.KnowledgeRecallApproved(p)
		return &out, err
	})
}

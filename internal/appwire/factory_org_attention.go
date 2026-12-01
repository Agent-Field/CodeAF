package appwire

import (
	"net/http"
	"strconv"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureNextAttention = "work_next_attention"

func init() {
	const attention = "work.next_attention"
	type attentionParams struct {
		OrgConn
		WS string `json:"ws"`
	}
	methods[attention] = orgMethod[attentionParams, api.AttentionResult](attention, func(p attentionParams) (OrgRequest, error) {
		base, err := orgWorkstreamPath(p.WS)
		return OrgRequest{Method: http.MethodGet, Path: base + "/next-attention"}, err
	})
	const gate = "factory.jobs.next_gate"
	type gateParams struct {
		attentionParams
		Job int `json:"job"`
	}
	methods[gate] = orgMethod[gateParams, api.AttentionResult](gate, func(p gateParams) (OrgRequest, error) {
		base, err := orgWorkstreamPath(p.WS)
		if err != nil {
			return OrgRequest{}, err
		}
		if p.Job <= 0 {
			return OrgRequest{}, Errorf(CodeBadParams, "job must be a positive job number")
		}
		return OrgRequest{Method: http.MethodGet, Path: base + "/jobs/" + strconv.Itoa(p.Job) + "/next-gate"}, nil
	})
}

package appwire

import (
	"strings"
	"time"
)

const FeatureAnswerApprovalBatch = "asks.answer_batch"

type ApprovalBatchDecision struct {
	BatchItem string `json:"batch_item"`
	Option    string `json:"option"`
}

type ApprovalBatchAnswer struct {
	Agent    string                  `json:"agent"`
	ID       string                  `json:"id"`
	Rev      string                  `json:"rev"`
	ClientID string                  `json:"client_id"`
	Rows     []ApprovalBatchDecision `json:"rows"`
	Why      string                  `json:"why,omitempty"`
}

type PermissionBatchRow struct {
	BatchItem string `json:"batch_item"`
	Words     string `json:"words"`
	State     string `json:"state"`
}

type PermissionBatchReceipt struct {
	Ask    string               `json:"ask"`
	Turn   uint64               `json:"turn"`
	At     time.Time            `json:"at"`
	Source AskSource            `json:"source"`
	Rows   []PermissionBatchRow `json:"rows"`
}

type ApprovalBatchResult struct {
	EntryID string                 `json:"entry_id"`
	Receipt PermissionBatchReceipt `json:"receipt"`
}

type approvalBatchAnswerer interface {
	AnswerApprovalBatch(ApprovalBatchAnswer) (ApprovalBatchResult, error)
}

func init() {
	methods[FeatureAnswerApprovalBatch] = typed(func(e Engine, p ApprovalBatchAnswer) (*ApprovalBatchResult, error) {
		door, ok := e.(approvalBatchAnswerer)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not answer approval batches")
		}
		if strings.TrimSpace(p.Agent) == "" || strings.TrimSpace(p.ID) == "" ||
			strings.TrimSpace(p.Rev) == "" || strings.TrimSpace(p.ClientID) == "" || len(p.ClientID) > 128 || len(p.Rows) == 0 {
			return nil, Errorf(CodeBadParams, "a batch answer needs an agent, ask, rev, client_id and decisions")
		}
		for _, row := range p.Rows {
			if row.BatchItem == "" || (row.Option != OptionAllowOnce && row.Option != OptionDeny) {
				return nil, Errorf(CodeBadParams, "each row needs a batch_item and allow_once or deny")
			}
		}
		out, err := door.AnswerApprovalBatch(p)
		return &out, err
	})
}

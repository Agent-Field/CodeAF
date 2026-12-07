package api

import (
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type ProjectTemplates struct {
	Templates []factory.ProjectTemplate `json:"templates"`
}

type ProjectTemplateApply struct {
	Name              string          `json:"name"`
	Owner             WorkstreamOwner `json:"owner"`
	Preview           bool            `json:"preview,omitempty"`
	PreviewID         string          `json:"preview_id,omitempty"`
	Activate          bool            `json:"activate,omitempty"`
	ApproveActivation bool            `json:"approve_activation,omitempty"`
}

type ProjectTemplateResult struct {
	PreviewID string                  `json:"preview_id,omitempty"`
	ExpiresAt *time.Time              `json:"expires_at,omitempty"`
	Template  factory.ProjectTemplate `json:"template"`
	Project   *Workstream             `json:"project,omitempty"`
	Name      string                  `json:"name"`
	Owner     WorkstreamOwner         `json:"owner"`
	Activate  bool                    `json:"activate"`
	Orders    []WorkstreamOrder       `json:"orders"`
}

package appwire

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/session"
)

const (
	FeatureModelAvailability = "models.availability"
	EventModelAvailability   = "models.availability_changed"
	CodeModelUnavailable     = "model_unavailable"
)

type ModelAvailabilityParams struct {
	Model string `json:"model"`
	Agent string `json:"agent,omitempty"`
}

type modelAvailabilityReader interface {
	ModelAvailability(ModelAvailabilityParams) (session.ModelAvailability, error)
}

func init() {
	methods[FeatureModelAvailability] = typed(func(e Engine, p ModelAvailabilityParams) (*session.ModelAvailability, error) {
		reader, ok := e.(modelAvailabilityReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not read model availability")
		}
		p.Model = strings.TrimSpace(p.Model)
		if p.Model == "" || len(p.Model) > 256 {
			return nil, Errorf(CodeBadParams, "choose a model to check")
		}
		out, err := reader.ModelAvailability(p)
		return &out, err
	})
}

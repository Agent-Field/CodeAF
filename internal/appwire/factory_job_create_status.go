package appwire

import (
	"context"

	"github.com/Agent-Field/codeaf/internal/factory/api"
)

const FeatureFactoryJobCreateStatus = "factory.job_create_status"

type FactoryJobCreateStatusParams struct {
	Factory  string `json:"factory"`
	ClientID string `json:"client_id"`
}

type factoryJobCreateReader interface {
	FactoryJobCreateStatus(context.Context, FactoryJobCreateStatusParams) (api.JobCreateStatus, error)
}

func init() {
	methods[FeatureFactoryJobCreateStatus] = typed(func(e Engine, p FactoryJobCreateStatusParams) (*api.JobCreateStatus, error) {
		door, ok := e.(factoryJobCreateReader)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not look up factory creates")
		}
		id, err := factoryID(p.Factory)
		if err != nil {
			return nil, err
		}
		p.Factory = id
		if !api.ValidJobCreateClientID(p.ClientID) {
			return nil, Errorf(CodeBadParams, "client_id must be a UUID")
		}
		ctx, cancel := factoryCall()
		defer cancel()
		out, err := door.FactoryJobCreateStatus(ctx, p)
		return &out, err
	})
}

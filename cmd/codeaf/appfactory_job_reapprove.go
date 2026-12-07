package main

import (
	"context"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var _ appwire.FactoryReapprover = (*appBackend)(nil)

// FactoryJobReapprove is the owner approving an acceptance that is not theirs:
// one POST to the factory's typed route, /v1/jobs/{id}/reapprove, with
// exactly the step and the version read, then the receipt read. The factory
// decides, inside its write, whether the caller is the job's recorded owner.
func (b *appBackend) FactoryJobReapprove(ctx context.Context, p appwire.FactoryJobReapproveParams) (appwire.FactoryJobActed, error) {
	return b.jobWrite(ctx, p.Factory, appwire.JobActReapprove, p.Job, "reapprove", struct {
		Step   string      `json:"step"`
		Expect *api.Expect `json:"expect,omitempty"`
	}{p.Step, p.Expect})
}

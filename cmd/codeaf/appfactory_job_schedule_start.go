package main

import (
	"context"
	"time"

	"github.com/Agent-Field/codeaf/internal/appwire"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

var _ appwire.FactoryStartScheduler = (*appBackend)(nil)

// FactoryJobScheduleStart sets or clears a Backlog job's scheduled start: one
// POST to the factory's /v1/jobs/{id}/schedule_start, then the receipt read.
// The factory decides, inside its write, who may set it and on which job.
func (b *appBackend) FactoryJobScheduleStart(ctx context.Context, p appwire.FactoryJobScheduleStartParams) (appwire.FactoryJobActed, error) {
	return b.jobWrite(ctx, p.Factory, appwire.JobActScheduleStart, p.Job, "schedule_start", struct {
		At     *time.Time  `json:"at,omitempty"`
		Label  string      `json:"label,omitempty"`
		Expect *api.Expect `json:"expect,omitempty"`
	}{p.At, p.Label, p.Expect})
}

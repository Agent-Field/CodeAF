package main

import (
	"context"

	"github.com/Agent-Field/codeaf/internal/appwire"
)

// FactorySetupReadiness uses one passive request and the hub's credential
// recheck. An older server has no readiness projection.
func (b *appBackend) FactorySetupReadiness(ctx context.Context, id string) (appwire.FactorySetupReadiness, error) {
	ctx = context.WithValue(ctx, appFactoryPassiveRead{}, true)
	var out appwire.FactorySetupReadiness
	err := b.factoryHub().read(ctx, id, "/v1/setup/readiness", appFactorySmall, &out)
	return out, err
}

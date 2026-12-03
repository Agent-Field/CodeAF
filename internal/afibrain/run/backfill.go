package run

import (
	"context"
	"errors"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

// Backfill runs first connect over days of history once.
func (r *Runner) Backfill(ctx context.Context, scope ab.Scope, source string, days int, now time.Time) (wire.Backfill, error) {
	return wire.Backfill{}, errors.New("not yet")
}

package agentjob

import (
	"context"
	"errors"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var errTodo = errors.New("todo")

func (j *Jobs) Steer(ctx context.Context, scope ab.Scope, channelID, text string) (string, error) {
	return "", errTodo
}
func (j *Jobs) Header(ctx context.Context, scope ab.Scope, channelID string) (*wire.AgentHeader, error) {
	return nil, errTodo
}

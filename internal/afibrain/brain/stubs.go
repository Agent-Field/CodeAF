package brain

import (
	"context"
	"errors"
	"time"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
	"github.com/Agent-Field/codeaf/internal/afibrain/memory"
	"github.com/Agent-Field/codeaf/internal/afibrain/store"
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
)

var errNotYet = errors.New("not built")

func (b *Brain) ChannelAct(context.Context, ab.Scope, wire.ChannelActParams) (wire.ChannelRow, error) {
	return wire.ChannelRow{}, errNotYet
}
func (b *Brain) ChannelDraft(context.Context, ab.Scope, string) (wire.Draft, error) {
	return wire.Draft{}, errNotYet
}
func (b *Brain) ChannelCreate(context.Context, ab.Scope, wire.Draft) (wire.ChannelRow, string, error) {
	return wire.ChannelRow{}, "", errNotYet
}
func (b *Brain) ChannelSteer(context.Context, ab.Scope, string, string) (wire.ChannelRow, string, error) {
	return wire.ChannelRow{}, "", errNotYet
}
func (b *Brain) ThreadAct(context.Context, ab.Scope, wire.ThreadActParams) (wire.ThreadRow, error) {
	return wire.ThreadRow{}, errNotYet
}
func (b *Brain) ThreadReply(context.Context, ab.Scope, string, string) ([]ab.Post, error) {
	return nil, errNotYet
}
func (b *Brain) AskAnswer(context.Context, ab.Scope, wire.AskAnswerParams) (wire.AskAnswered, error) {
	return wire.AskAnswered{}, errNotYet
}
func (b *Brain) HomeItems(context.Context, ab.Scope, wire.HomeItemsParams) (wire.HomePage, error) {
	return wire.HomePage{}, errNotYet
}
func (b *Brain) HomeSend(context.Context, ab.Scope, wire.HomeSendParams) ([]wire.HomeItem, error) {
	return nil, errNotYet
}
func (b *Brain) WhatsNew(context.Context, ab.Scope) ([]wire.HomeItem, error) { return nil, errNotYet }
func (b *Brain) Today(context.Context, ab.Scope) (wire.Today, error)         { return wire.Today{}, errNotYet }
func (b *Brain) Memory(context.Context, ab.Scope) (memory.MemoryView, error) {
	return memory.MemoryView{}, errNotYet
}
func (b *Brain) MemoryEdit(context.Context, ab.Scope, string, string) (store.MemoryFact, error) {
	return store.MemoryFact{}, errNotYet
}
func (b *Brain) MemoryForget(context.Context, ab.Scope, string) error { return errNotYet }
func (b *Brain) Status(context.Context, ab.Scope) (wire.Status, error) {
	return wire.Status{}, errNotYet
}
func (b *Brain) PostThreadRow(context.Context, ab.Scope, string, string, string, time.Time) (wire.HomeItem, error) {
	return wire.HomeItem{}, errNotYet
}

package main

import (
	"github.com/Agent-Field/codeaf/internal/afibrain/wire"
	"github.com/Agent-Field/codeaf/internal/appwire"
)

var _ appwire.AfiMessagesNotifier = (*appBackend)(nil)

// AfiMessagesChanged announces afi.messages.changed: a write to one of
// Afi's conversations (a post, reply, quote, reaction, edit or delete, or a
// steer that joined a channel's messages). The desk reads it again.
func (b *appBackend) AfiMessagesChanged(ev appwire.AfiMessagesChanged) {
	b.emit.Emit(appwire.EventAfiMessagesChanged, ev)
}

// afiLiveMessagesBrain is the live-status brain that still serves Afi's
// messages: the status wrapper embeds only wire.Brain, which would hide
// afi.messages from the app.
type afiLiveMessagesBrain struct {
	afiLiveStatusBrain
	wire.Messages
}

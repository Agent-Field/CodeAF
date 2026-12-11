package session

import (
	"encoding/json"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/provider"
)

// reasoningBuffer is one streamed assistant step's continuation metadata. It
// is separate from partialBuffer because an interrupted answer may preserve
// visible text, while an attempt that did not complete must never preserve a
// half-reasoned continuation.
type reasoningBuffer struct {
	reasoning provider.MessageReasoning
	// model is the slug the attempt in progress was sent to. It is stamped
	// per attempt (loop.go) because a step can hop models mid-loop, and it
	// rides out on the snapshot so a later /model switch knows whose working
	// this was and leaves it home.
	model string

	// first and last are when the attempt's first and latest reasoning
	// arrived: the step's thinking time ([provider.MessageReasoning.ThinkingMS]).
	first, last time.Time
}

func (a *Agent) alignReasoningLocked() {
	switch {
	case len(a.messageReasoning) < len(a.messages):
		a.messageReasoning = append(a.messageReasoning,
			make([]provider.MessageReasoning, len(a.messages)-len(a.messageReasoning))...)
	case len(a.messageReasoning) > len(a.messages):
		a.messageReasoning = a.messageReasoning[:len(a.messages)]
	}
}

func (b *reasoningBuffer) reset() {
	b.reasoning = provider.MessageReasoning{}
	b.first, b.last = time.Time{}, time.Time{}
}

// begin resets the buffer for one attempt and names the model it is going to.
func (b *reasoningBuffer) begin(model string) {
	b.reset()
	b.model = model
}

func (b *reasoningBuffer) write(event provider.StreamEvent) { b.writeAt(event, time.Now()) }

func (b *reasoningBuffer) writeAt(event provider.StreamEvent, at time.Time) {
	if b == nil || event.Kind != provider.StreamReasoning {
		return
	}
	// THE THINKING IS TIMED WHATEVER CHANNEL IT CAME ON: working fenced in the
	// answer is not replayed, but the person watched it all the same.
	if event.ReasoningRedacted || event.Delta != "" || len(event.ReasoningDetails) > 0 {
		if b.first.IsZero() {
			b.first = at
		}
		b.last = at
	}
	// WORKING THAT CAME OUT OF THE ANSWER CHANNEL IS NOT A CONTINUATION. It was
	// fenced inside `content` and the endpoint never gave it a reasoning field
	// (internal/provider's answer.go), so there is nothing to replay it under —
	// and the encoder refuses an unnamed field outright rather than guess
	// ([provider.MessageReasoning]). It is shown and never sent back.
	if event.FromAnswer || event.ReasoningRedacted {
		return
	}
	if b.reasoning.Field == "" && event.ReasoningField != "" {
		b.reasoning.Field = event.ReasoningField
	}
	b.reasoning.Text += event.Delta
	b.reasoning.Details = joinReasoningDetails(b.reasoning.Details, event.ReasoningDetails)
}

// thought says the attempt thought at all, on whatever channel: working that
// came fenced in the answer counts, though it is never replayed.
func (b *reasoningBuffer) thought() bool { return b != nil && !b.first.IsZero() }

func (b *reasoningBuffer) snapshot() provider.MessageReasoning {
	if b == nil {
		return provider.MessageReasoning{}
	}
	kept := b.reasoning
	kept.Details = assembledReasoningDetails(kept.Details)
	if kept.Text != "" || len(kept.Details) > 0 {
		kept.Model = b.model
	}
	if !b.first.IsZero() {
		kept.ThinkingMS = b.last.Sub(b.first).Milliseconds()
	}
	return kept
}

// joinReasoningDetails and assembledReasoningDetails are provider's
// ([provider.JoinReasoningDetails], [provider.AssembleReasoningDetails]), so a
// caller outside a session replays a tool turn's reasoning the same way.
func joinReasoningDetails(current, next json.RawMessage) json.RawMessage {
	return provider.JoinReasoningDetails(current, next)
}

func assembledReasoningDetails(raw json.RawMessage) json.RawMessage {
	return provider.AssembleReasoningDetails(raw)
}

func (a *Agent) recordAssistant(message ai.Message, reasoning provider.MessageReasoning, runs ...string) {
	a.recordPresentedAssistant(message, reasoning, nil, runs...)
}

// snapshotWithReasoning takes both aligned slices under one lock. THE SIDECAR
// ALWAYS HAS THE TRANSCRIPT'S LENGTH, so no concurrent append can put model
// working beside the wrong assistant message.
func (a *Agent) snapshotWithReasoning() ([]ai.Message, []provider.MessageReasoning) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.alignReasoningLocked()
	messages := append([]ai.Message(nil), a.messages...)
	hasReasoning := false
	for _, carried := range a.messageReasoning {
		if carried.Text != "" || len(carried.Details) > 0 {
			hasReasoning = true
			break
		}
	}
	if !hasReasoning {
		return messages, nil
	}
	reasoning := append([]provider.MessageReasoning(nil), a.messageReasoning...)
	return messages, reasoning
}

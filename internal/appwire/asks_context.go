package appwire

import (
	"strings"

	"github.com/Agent-Field/codeaf/internal/factory"
)

// asks.context is Catch me up for an ask on this computer: a short private
// summary of why it is asked and what each answer would do, written by one
// small model call from the ask and the conversation that raised it. It is the
// local twin of the organization's afi.asks.context, in the same shape.
//
// IT NEVER TOUCHES THE ASK. The summary is read beside the card; answering,
// holding or putting the ask aside goes by the asks.* doors as before.
const MethodAsksContext = "asks.context"

// FeatureAsksContext says this engine serves asks.context.
const FeatureAsksContext = "asks-context"

// AskContextTextMax is the most card text asks.context reads, in bytes.
const AskContextTextMax = 4096

// AskContextParams are asks.context's params. AskID is the id asks.list gave,
// or a stable id the surface made for a card that has none (an inline ask);
// Agent is the agent the ask belongs to and may be empty for an inline ask.
// Text is the card as the person sees it (question, options, context,
// buttons): the whole input for an ask the engine does not know, and extra
// context for one it does. It is untrusted data.
type AskContextParams struct {
	Agent string `json:"agent"`
	AskID string `json:"askId"`
	Text  string `json:"text"`
}

// AskContexter is an engine that serves asks.context.
type AskContexter interface {
	AskContext(p AskContextParams) (*factory.AfiAskContext, error)
}

// CodeAskContext is asks.context's refusal: the summary was not written. Its
// detail is an [AskContextRefusal] saying why.
const CodeAskContext = "ask_context"

// AskContextRefusal is why asks.context wrote no summary: no_key (no
// OpenRouter connection), no_ask (no such ask and no card text), answered (the
// ask is no longer open), too_costly (the call would pass its price ceiling)
// or failed (the model call or its reply failed).
type AskContextRefusal struct {
	Reason string `json:"reason" enum:"no_key,no_ask,answered,too_costly,unavailable,failed"`
}

// The reasons of an [AskContextRefusal].
const (
	AskContextNoKey     = "no_key"
	AskContextNoAsk     = "no_ask"
	AskContextAnswered  = "answered"
	AskContextTooCostly = "too_costly"
	// AskContextUnavailable is a summary model that is unset or has no price:
	// the call is refused rather than estimated.
	AskContextUnavailable = "unavailable"
	AskContextFailed      = "failed"
)

// AskContextRefused is the refusal for reason, with the sentence the surface
// can show.
func AskContextRefused(reason, format string, args ...any) *Error {
	err := Errorf(CodeAskContext, "Afi couldn't write the summary: "+format, args...)
	err.Detail = AskContextRefusal{Reason: reason}
	return err
}

func withAsksContextFeature(h Hello, e Engine) Hello {
	if _, ok := e.(AskContexter); ok {
		h = withFeature(h, FeatureAsksContext)
	}
	return h
}

func init() {
	methods[MethodAsksContext] = typed(func(e Engine, p AskContextParams) (*factory.AfiAskContext, error) {
		c, ok := e.(AskContexter)
		if !ok {
			return nil, Errorf(CodeUnknownMethod, "this engine does not serve %s", MethodAsksContext)
		}
		if strings.TrimSpace(p.AskID) == "" {
			return nil, Errorf(CodeBadParams, "%s needs an askId", MethodAsksContext)
		}
		if len(p.Text) > AskContextTextMax {
			return nil, Errorf(CodeBadParams, "%s reads at most %d bytes of card text", MethodAsksContext, AskContextTextMax)
		}
		return c.AskContext(p)
	})
}

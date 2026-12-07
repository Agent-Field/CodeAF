package provider

import (
	"context"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// A BILLED RESPONSE IS BANKED WHEN IT ARRIVES, NOT WHEN THE WORK LANDS.
//
// THE DEFECT THIS ANSWERS. A leaf's spend used to reach the journal exactly
// once, from the executor's in-memory total, on the way out of the run
// (resident.Runner.recordSpend). Every ending that returns no outcome therefore
// returned no money either: the ink run of 2026-08-29 made a hundred and nine
// billed calls over seventeen minutes, was given up on by its watchdog, and
// left a store whose usage table held one row — the planner's — and a cost.json
// reading $0.000228 for a run that had written a twenty-six kilobyte patch.
// The transcript had been hardened against exactly these endings a wave
// earlier, with a flush on each side of the abandonment; the money had no
// equivalent, so a $0.85 leaf and a free one were the same row.
//
// The fix is not another flush on another ending — there is always one more
// ending. The fact that was missing is that THE PROVIDER ALREADY KNOWS WHAT
// EACH CALL COST at the moment it decodes the answer, and this adapter is the
// one door every outbound call in the process passes through (calllog.go says
// so, and writes its own per-call row here for the same reason). So the row is
// written where the fact is known, and a turn roll-up becomes a second kind of
// record rather than the only one.
//
// It is reported through the context exactly as the transcript sink and the
// liveness span already are (exec.WithTranscript, exec.WithLiveness), because
// the adapter underneath is shared by every agent in the process and the call
// is the only thing that knows whose call it is. Nobody listening is the
// ordinary case — a unit test, a bench harness, a client built for one probe —
// and costs one type assertion.
//
// A SECOND DOOR reports calls the wire never priced. [WithReconcile] is kept
// apart from [WithBilling] because the ordinary response and the provider's
// later receipt are mutually exclusive facts: one sink fires for a usage block
// and the other fires only when that block never arrived. Keeping those doors
// separate is what makes it impossible for one call to be banked through both.

// Billed is one model response the provider charged for, as the adapter read it
// off the wire. It carries the node the call belongs to so a listener does not
// have to re-derive it: the same [WithCallNode] the call log is keyed by names
// the work, and a call made without one is spend nobody can file.
type Billed struct {
	// GenerationID identifies the provider receipt for this physical attempt.
	GenerationID string
	// Node is what [WithCallNode] named, empty when nothing did.
	Node string
	// Model is who actually served the call: the concrete id the provider
	// names in its answer when it names one — a floating alias such as
	// `~deepseek/deepseek-v4-flash-latest` resolves on the router's side, per
	// request, and the answer says what it resolved to — and otherwise the
	// rung a panel picked or an escalation moved to.
	Model string
	// Requested is the id the call went out asking for — the pin or the
	// configured model, alias and all — and equals Model when the provider
	// named nothing. Pricing and lane keys that are spelled by the configured
	// slug read this one.
	Requested string
	// ReportedModel is the model ID in the answer, when the provider supplied
	// one. Strict callers retain this evidence even when rejecting a substitution.
	ReportedModel string
	// The four figures the usage table holds. CachedTokens is the share of
	// PromptTokens the provider billed at the cached rate.
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
	Cost             float64
	// Billing is the fact the answered attempt went out under, captured at
	// that attempt (billingfact.go). It rides a late receipt unchanged, so a
	// receipt is billed as the road that was charged rather than as whatever
	// the client says when the receipt arrives.
	Billing BillingFact
}

// Empty reports a response the adapter cannot bill: the provider sent no usage
// block, or sent one that says nothing was spent. Neither is written down —
// guessing at a number is worse than a gap, and the gap is visible as a call
// the ledger did not see rather than as money the ledger invented.
func (b Billed) Empty() bool {
	return b.PromptTokens == 0 && b.CompletionTokens == 0 && b.Cost == 0
}

// BillingSink is told what one response cost, as soon as it is decoded. An
// implementation must be safe for concurrent use: a leaf's batch of parallel
// tools can each be waiting on a call of their own.
type BillingSink func(Billed)

// Reconciled delivers a final receipt or retained measured interim usage.
// Found says usable measured figures exist; Interim distinguishes the fallback.
// PriceMissing says the measured figures did not include a monetary charge.
type Reconciled struct {
	// Tag identifies the purpose of the original call.
	Tag string
	// Interim marks measured usage retained when a final receipt was unavailable.
	Interim bool
	// PriceMissing distinguishes token-only measurements from an explicit zero price.
	PriceMissing bool
	Billed
	// Ref is the provider's generation id, and is empty when the stream never
	// named the call well enough for a receipt to be requested.
	Ref string
	// Reason is the cut's own word, or the ending that left the stream without
	// a usage block.
	Reason string
	// Hedged says this was a rescue arm, so any money on its receipt is waste.
	Hedged bool
	// Found says measured figures are available. False means the figures above
	// stay empty and the missing price is counted instead.
	Found bool
}

// ReconcileSink is told exactly once what became of an unpriced call. Like a
// billing sink it must be safe for concurrent use, because separate calls can
// finish without their usage blocks at the same instant.
type ReconcileSink func(Reconciled)

// ReceiptPending is told the moment a receipt is queued for a call whose
// stream ended without its usage block, and answers the function to call once
// that receipt's one answer has reached the [ReconcileSink]. The answer is
// called exactly once, found or not, so a count kept with it always comes back
// to zero.
//
// IT EXISTS FOR WORK WHOSE BOOKS CLOSE. A receipt is fetched in the background
// on a schedule that runs for seconds after the call returned, and a caller
// that reads its total and closes its books the moment its last call ends
// reads a total without that money — the stopped senior-dev runs of
// 2026-09-23 lost their in-flight call exactly so, about twenty seconds before
// its receipt arrived. With this armed, such a caller can wait (bounded by
// [ReceiptWait]) for what it is still owed before it reads the total.
type ReceiptPending func() (done func())

type billingContextKey struct{}
type reconcileContextKey struct{}
type receiptPendingContextKey struct{}
type receiptSettlementContextKey struct{}
type unmeteredReceiptsContextKey struct{}
type finalReceiptsContextKey struct{}

// WithBilling arms one piece of work's banking. Like the transcript sink it
// belongs to the work rather than to the client, because one client serves
// every node in the process.
func WithBilling(ctx context.Context, sink BillingSink) context.Context {
	if sink == nil {
		return ctx
	}
	return context.WithValue(ctx, billingContextKey{}, sink)
}

// WithReconcile arms one piece of work for a receipt that arrives after its
// call has already ended. It is separate from [WithBilling] so an ordinary
// usage block and a late receipt can never both bank the same call.
func WithReconcile(ctx context.Context, sink ReconcileSink) context.Context {
	if sink == nil {
		return ctx
	}
	return context.WithValue(ctx, reconcileContextKey{}, sink)
}

// WithReceiptPending arms one piece of work to be told about every receipt
// queued on its behalf and when each was answered ([ReceiptPending]). It
// changes nothing about how a receipt is fetched or banked: the money still
// reaches the work through [WithReconcile] alone.
func WithReceiptPending(ctx context.Context, pending ReceiptPending) context.Context {
	if pending == nil {
		return ctx
	}
	return context.WithValue(ctx, receiptPendingContextKey{}, pending)
}

// WithReceiptSettlement registers the lifetime of receipts that still owe
// accounting, including unmetered answers that do not delay the next job step.
// The returned release runs after the receipt sink, even if queue admission fails.
// Stage readiness remains the separate responsibility of WithReceiptPending.
func WithReceiptSettlement(ctx context.Context, pending ReceiptPending) context.Context {
	return context.WithValue(ctx, receiptSettlementContextKey{}, pending)
}

// WithUnmeteredReceipts arms one piece of work to have an answer that arrived
// whole but carried no usage block settled the way a cut one is ([Client.settle]):
// its receipt is asked for by generation id, or it is told as a call nobody
// could price. Without it such an answer is billed nowhere and said nowhere,
// which is every other caller's behaviour, left alone on purpose.
//
// IT IS OPT-IN BECAUSE IT IS NEW MONEY ON AN OLD ROAD. A program's model API
// arms it (internal/provider/modelapi): its runs are held to a dollar ceiling
// and read as one account, and true-myth's call 7483768e of 2026-09-23 — a 200
// on kimi-k2.6 after nearly eight seconds with no usage block — was in no book
// at all. A direct service is untouched either way, because settle stops at
// one: its missing usage block is a subscription's silence, not a charge.
func WithUnmeteredReceipts(ctx context.Context) context.Context {
	return context.WithValue(ctx, unmeteredReceiptsContextKey{}, true)
}

// WithFinalReceipts asks for a failed call's final receipt even when its stream
// carried interim usage. Successful unmetered answers also seek a receipt.
// Callers bank successful usage themselves and must not also install a billing sink.
func WithFinalReceipts(ctx context.Context) context.Context {
	return context.WithValue(WithUnmeteredReceipts(ctx), finalReceiptsContextKey{}, true)
}

func finalReceiptsFrom(ctx context.Context) bool {
	armed, _ := ctx.Value(finalReceiptsContextKey{}).(bool)
	return armed
}

// unmeteredReceiptsFrom reports whether [WithUnmeteredReceipts] armed ctx.
func unmeteredReceiptsFrom(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	armed, _ := ctx.Value(unmeteredReceiptsContextKey{}).(bool)
	return armed
}

// receiptPendingFrom reads back what [WithReceiptPending] armed, or nil.
func receiptPendingFrom(ctx context.Context) ReceiptPending {
	if ctx == nil {
		return nil
	}
	pending, _ := ctx.Value(receiptPendingContextKey{}).(ReceiptPending)
	return pending
}

// billingFrom reads back the sink WithBilling armed, or nil.
func billingFrom(ctx context.Context) BillingSink {
	if ctx == nil {
		return nil
	}
	sink, _ := ctx.Value(billingContextKey{}).(BillingSink)
	return sink
}

// reconcileFrom reads back the sink [WithReconcile] armed, or nil.
func reconcileFrom(ctx context.Context) ReconcileSink {
	if ctx == nil {
		return nil
	}
	sink, _ := ctx.Value(reconcileContextKey{}).(ReconcileSink)
	return sink
}

// bill reports one decoded response to whoever is banking this work.
//
// It is called from the two places a billed answer is decoded — the whole-body
// completion and the end of a stream — and from nowhere else, so a call that is
// retried, repaired or relaxed banks once per answer the provider actually
// returned, which is once per answer it actually charged for.
//
// The model named is whoever ANSWERED, read the way the pool's own billing
// reads it: the slot's model unless the routing lane recorded a served rung,
// because a row naming the model somebody asked for is a row that cannot be
// summed per model after an escalation.
func (c *Client) bill(ctx context.Context, model string, response *ai.Response, traces ...*callTrace) {
	// THE ATTEMPT'S OWN TOKEN HEARS THE PRICE FIRST AND INDEPENDENTLY of every
	// sink below (attemptobserver.go): Billed.Empty cannot tell a stated zero
	// from a missing figure, so the typed fact is read straight off the usage
	// block. An answer with no usage block is unknown, never zero.
	handle := attemptOf(traces...)
	if response == nil || response.Usage == nil {
		handle.unknown()
		return
	}
	handle.financial(costFrom(response.Usage.Cost))
	c.bankBilledUsage(ctx, model, response, traces...)
}

// bankBilledUsage preserves the existing usage consumers independently of the
// observed attempt's final price. An interrupted stream may have interim usage;
// its observed token still needs its own final receipt.
func (c *Client) bankBilledUsage(ctx context.Context, model string, response *ai.Response, traces ...*callTrace) {
	// THE CALLER'S SLOT HEARS THE ROAD BEFORE ANY SINK IS ASKED FOR, because a
	// session banks the answer itself and arms no sink: the fact has to reach
	// it beside the answer or not at all.
	fact := c.answeredBilling(traces...)
	noteAnsweredBilling(ctx, fact)
	sink := billingFrom(ctx)
	if sink == nil {
		return
	}
	if served := CallFrom(ctx).Model(); served != "" {
		model = served
	}
	billed := Billed{
		GenerationID:     canonicalGenerationID(response.ID),
		Node:             callNode(ctx),
		Model:            servedModelOr(response.Model, model),
		Requested:        model,
		ReportedModel:    response.Model,
		PromptTokens:     response.Usage.PromptTokens,
		CompletionTokens: response.Usage.CompletionTokens,
		CachedTokens:     response.Usage.CacheReadTokens(),
		Billing:          fact,
	}
	if response.Usage.Cost != nil {
		billed.Cost = *response.Usage.Cost
	}
	if billed.Empty() {
		return
	}
	sink(billed)
}

// ResolvedFrom is the id this call asked for when the provider served it under
// another — a floating alias it resolved — and empty when the two agree. It is
// what a ledger row records beside Model.
func (b Billed) ResolvedFrom() string {
	requested := strings.TrimSpace(b.Requested)
	if requested == strings.TrimSpace(b.Model) {
		return ""
	}
	return requested
}

// servedModelOr is the model the provider named in its answer, or the model
// that was asked for when the answer named none.
func servedModelOr(reported, requested string) string {
	if reported = strings.TrimSpace(reported); reported != "" {
		return reported
	}
	return requested
}

// billAnswered bills an answer that arrived whole. One with no usage block is
// settled like a cut one when the work asked for that ([WithUnmeteredReceipts]),
// and billed the ordinary way — which banks nothing for it — otherwise.
func (c *Client) billAnswered(ctx context.Context, model string, response *ai.Response, answerBytes int, traces ...*callTrace) {
	noPrice := response != nil && (response.Usage == nil || QuoteBudgetFrom(ctx) != nil && !confirmedQuotedUsage(response.Usage))
	if noPrice && unmeteredReceiptsFrom(ctx) {
		// A direct client's receipt bearer belongs to its original service.
		// Preserve the whole-answer boundary until recovery can carry the
		// overflow attempt's own credential to its different host.
		if c.config.Direct && !finalReceiptsFrom(ctx) {
			return
		}
		c.settle(ctx, model, response, receiptUnmeteredReason, answerBytes, traces...)
		return
	}
	c.bill(ctx, model, response, traces...)
}

// BillingSinkFrom and CallNodeFrom read back what a leaf's context was armed
// with. They exist for the surfaces that arm it and the tests that check they
// did: arming billing is one line at three call sites, and a call site that
// silently armed nothing is exactly the shape of the defect this file answers.
func BillingSinkFrom(ctx context.Context) BillingSink { return billingFrom(ctx) }

// ReconcileSinkFrom reads back the receipt sink [WithReconcile] armed, or nil.
func ReconcileSinkFrom(ctx context.Context) ReconcileSink { return reconcileFrom(ctx) }

// UnmeteredReceiptsFrom reports whether [WithUnmeteredReceipts] armed ctx.
func UnmeteredReceiptsFrom(ctx context.Context) bool { return unmeteredReceiptsFrom(ctx) }

// ReceiptPendingFrom reads back what [WithReceiptPending] armed, or nil — for a
// scripted funnel that owes a receipt the way the provider's own does.
func ReceiptPendingFrom(ctx context.Context) ReceiptPending { return receiptPendingFrom(ctx) }

// CallNodeFrom is the node WithCallNode named, empty when nothing did.
func CallNodeFrom(ctx context.Context) string { return callNode(ctx) }

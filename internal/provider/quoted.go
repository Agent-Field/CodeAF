package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/catalog"
)

// CompleteQuoted sends one OpenRouter text completion at caller-approved
// prompt and completion prices (USD per million tokens). The quote funds one
// request, so dispatch cannot redirect, retry, hedge, or relax its ceilings.
func (c *Client) CompleteQuoted(ctx context.Context, messages []ai.Message, tokens int, prompt, completion float64) (*ai.Response, error) {
	request, err := c.newRequest(messages, []ai.Option{ai.WithMaxTokens(tokens)})
	if err != nil {
		return nil, err
	}
	return c.completeQuotedRequest(ctx, request, prompt, completion, nil)
}

func (c *Client) completeQuotedRequest(ctx context.Context, request *ai.Request, prompt, completion float64, attempted *bool) (*ai.Response, error) {
	_, throughDoor := ctx.Value(factoryQuoteIDKey{}).(string)
	if c.config.Direct || (c.config.BaseURL != catalog.DefaultBaseURL && !throughDoor) ||
		request.MaxTokens == nil || *request.MaxTokens <= 0 ||
		!(prompt >= 0 && completion >= 0) || math.IsInf(prompt, 0) || math.IsInf(completion, 0) {
		return nil, errors.New("quoted completion needs an OpenRouter model and finite price and token limits")
	}
	zero := 0.0
	request.Stream = false
	knobs := knobsFrom(ctx)
	knobs.quotedPrice = &maxPrice{Prompt: prompt, Completion: completion, Request: &zero}
	knobs.quotedAttempt = attempted
	began, logBegan := c.clock(), logNow()
	defer func() {
		c.closeOpenAttempt(ctx, knobs.trace, endedBy(ctx))
		knobs.trace.finishAttempt()
	}()
	response, err := c.sendShaped(ctx, request, knobs, false)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, maxErrorPeek))
		refusal := apiError(response.StatusCode, body)
		// Only the Factory door signs local refusals. An upstream 402
		// without a receipt still leaves the charge unresolved.
		if e, ok := RefusalFrom(refusal); throughDoor && ok && e.OrgDoor && attempted != nil {
			*attempted = false
		}
		var decoded servedResponse
		var paid *ai.Response
		if json.Unmarshal(body, &decoded) == nil {
			reply := decoded.Response
			reply.Usage, _ = decoded.Usage.mergeInto(reply.Usage, 0)
			if confirmedQuotedUsage(reply.Usage) {
				paid = &reply
				c.bill(ctx, c.modelFor(request), paid, knobs.trace)
			}
		}
		c.record(recordFacts{ctx: ctx, request: request, knobs: knobs, began: logBegan,
			status: response.StatusCode, err: refusal, responseBody: body, response: paid})
		c.refuseUpstream(request, knobs, refusal, "", retryAfter(response))
		return paid, refusal
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read completion: %w", err)
	}
	reply, _, err := c.completionInOnePiece(ctx, request, knobs, body, response.StatusCode, began, logBegan, false)
	return reply, err
}

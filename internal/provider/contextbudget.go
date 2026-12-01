package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
)

// ContextBudget describes the conversation whose next request is being encoded.
// The provider applies it after tool schemas, replayed reasoning and routing
// preferences have been assembled, so the check measures what will be sent.
type ContextBudget struct {
	Window      int
	Reserve     int
	PromptFloor int
}
type contextBudgetKey struct{}

func WithContextBudget(ctx context.Context, budget ContextBudget) context.Context {
	return context.WithValue(ctx, contextBudgetKey{}, budget)
}
func contextBudgetFrom(ctx context.Context) ContextBudget {
	budget, _ := ctx.Value(contextBudgetKey{}).(ContextBudget)
	return budget
}

// ContextLimit is an endpoint's stated total window, never a rejected prompt's
// size. The key includes the account's base URL and the serving endpoint.
type ContextLimit struct {
	Base     string    `json:"base"`
	Model    string    `json:"model"`
	Provider string    `json:"provider,omitempty"`
	Tokens   int       `json:"tokens"`
	At       time.Time `json:"at,omitempty"`
}

// A router's endpoint list changes during a long session. Half an hour is the
// same hold used for a serving refusal in the lane sheet: long enough to avoid
// relearning on each turn, short enough to let a changed endpoint recover.
const servingFactHold = 30 * time.Minute

func contextLimitKey(base, model, endpoint string) string {
	return strings.TrimRight(strings.ToLower(base), "/") + "\n" + normalizeModel(model) + "\n" + strings.ToLower(strings.TrimSpace(endpoint))
}
func (c *Client) rememberContextLimit(model string, failure *APIError) {
	if failure == nil || !failure.Overflow || failure.Local || failure.ContextLimit <= 0 {
		return
	}
	limit := ContextLimit{Base: c.config.BaseURL, Model: normalizeModel(model), Provider: failure.Provider, Tokens: failure.ContextLimit}
	changed := storeContextLimit(limit)
	failure.BudgetChanged = changed
	// The same limit is still fresh evidence; its new date must survive restart
	// without treating it as a new budget for recovery.
	quirks.persist()
}

// storeContextLimit records one endpoint's stated window and reports whether
// it is news. The memo's lock is released by a defer, so a panic inside cannot
// leave every later request waiting on it.
func storeContextLimit(limit ContextLimit) bool {
	now := time.Now()
	if limit.At.IsZero() || limit.At.After(now) {
		limit.At = now
	}
	key := contextLimitKey(limit.Base, limit.Model, limit.Provider)
	quirks.mutex.Lock()
	defer quirks.mutex.Unlock()
	if quirks.contextLimits == nil {
		quirks.contextLimits = make(map[string]ContextLimit)
	}
	old, known := quirks.contextLimits[key]
	quirks.contextLimits[key] = limit
	return !known || old.Tokens != limit.Tokens || !old.At.After(time.Now().Add(-servingFactHold))
}

// servingWindow takes the smallest known window among endpoints this request
// can reach. A strict pin excludes other endpoints; an advisory order does not.
// This is a read of the existing sheet and memo, with no network work.
//
// A TOOL REQUEST USES ONLY TOOL ENDPOINTS FOR LOCAL SIZING. Ranked routing
// sends `require_parameters`, but default Simple routing sends no provider
// object and the router can still send tools to a tool-less endpoint. A relayed
// overflow from that endpoint gets one resend before the caller compacts; its
// smaller learned limit does not cap later tool requests unless the person
// pinned that endpoint.
func (c *Client) servingWindow(model string, prefs *providerPrefs, claimed int, carriesTools bool) int {
	window, _ := c.servingWindowStated(model, prefs, claimed, carriesTools)
	return window
}

// servingWindowStated is [Client.servingWindow] plus whether the window in
// force is one an endpoint STATED in a size refusal. That refusal is evidence
// the endpoint's own default answer did not fit behind the prompt, which is
// what makes an explicit ceiling worth sending ([Client.budgetWire]).
func (c *Client) servingWindowStated(model string, prefs *providerPrefs, claimed int, carriesTools bool) (int, bool) {
	window, stated := claimed, false
	take := func(tokens int, fromRefusal bool) {
		if tokens > 0 && (window <= 0 || tokens < window) {
			window, stated = tokens, fromRefusal
		} else if fromRefusal && tokens > 0 && tokens == window {
			stated = true
		}
	}
	accepts := func(endpoint string) bool {
		if prefs == nil || endpoint == "" {
			return true
		}
		return !namesEndpoint(prefs.Ignore, endpoint) && (len(prefs.Only) == 0 || namesEndpoint(prefs.Only, endpoint))
	}
	toolSupport := map[string]bool{}
	if !c.config.Direct && c.baseServesLanes() {
		for _, row := range lanes.Default().Sheet().Rows(laneModel(model)) {
			toolSupport[strings.ToLower(strings.TrimSpace(row.ID.Lane))] = row.Facts.Tools
			if accepts(row.ID.Lane) && (!carriesTools || row.Facts.Tools) {
				take(row.Facts.Context, false)
			}
		}
	}
	for _, limit := range storedContextLimits(c.config.BaseURL, model) {
		if takesTools, known := toolSupport[strings.ToLower(strings.TrimSpace(limit.Provider))]; accepts(limit.Provider) && (!carriesTools || !known || takesTools || prefs != nil && len(prefs.Only) == 1 && namesEndpoint(prefs.Only, limit.Provider)) {
			take(limit.Tokens, true)
		}
	}
	return window, stated
}

// storedContextLimits is every window the memo holds for one account and
// model, whichever endpoint stated it.
func storedContextLimits(base, model string) []ContextLimit {
	want := contextLimitKey(base, model, "")
	quirks.mutex.Lock()
	defer quirks.mutex.Unlock()
	var limits []ContextLimit
	for _, limit := range quirks.contextLimits {
		if contextLimitKey(limit.Base, limit.Model, "") == want && !limit.At.IsZero() && limit.At.After(time.Now().Add(-servingFactHold)) {
			limits = append(limits, limit)
		}
	}
	return limits
}

// minimumContextAnswer is a useful short answer, not the desired reply size.
// A reserve is a ceiling: requiring thousands of unused output tokens made
// small-window conversations fail even when a substantial answer still fit.
const minimumContextAnswer = 512

// minimumContextThinking is the smallest thinking budget worth sending. Below
// it the budget is dropped and the effort travels as its word, which lets the
// endpoint size the pass inside the output ceiling instead; 1,024 is also the
// smallest budget Anthropic's endpoints accept.
const minimumContextThinking = 1024

// ContextSafetyTokens leaves room for tokenizer and chat-template differences.
// It grows with small windows and is bounded on million-token models.
func ContextSafetyTokens(window int) int { return min(8192, max(512, window/20)) }

// contextPreferences excludes known small endpoints only when an eligible
// endpoint advertises enough room. A hard demand or a preference-free request
// keeps its original window and may still be refused before dispatch.
func (c *Client) contextPreferences(model string, prefs *providerPrefs, claimed, prompt, answer int, tools bool) *providerPrefs {
	if c.config.Direct || !c.baseServesLanes() || !c.carriesPreferences() ||
		c.routing() == RoutingOff || c.pinnedLaneFor(model) != "" || (prefs != nil && len(prefs.Only) > 0) {
		return prefs
	}
	fits := func(window int) bool {
		return window > 0 && window-ContextSafetyTokens(window)-prompt >= answer
	}
	var small, wide []string
	for _, row := range lanes.Default().Sheet().Rows(laneModel(model)) {
		if tools && !row.Facts.Tools || prefs != nil && namesEndpoint(prefs.Ignore, row.ID.Lane) {
			continue
		}
		if fits(min(claimed, row.Facts.Context)) {
			wide = append(wide, row.ID.Lane)
		} else if row.Facts.Context > 0 {
			small = append(small, row.ID.Lane)
		}
	}
	for _, limit := range storedContextLimits(c.config.BaseURL, model) {
		if !fits(limit.Tokens) {
			if limit.Provider == "" {
				return prefs
			}
			small = append(small, limit.Provider)
		}
	}
	if len(small) == 0 {
		return prefs
	}
	for _, lane := range wide {
		if !namesEndpoint(small, lane) {
			if prefs == nil {
				prefs = &providerPrefs{}
			}
			return prefs.strike(small, "")
		}
	}
	return prefs
}

// budgetWire checks the encoded input and sizes a TOTAL output allowance,
// including thinking. It sends a ceiling when the natural answer would not
// fit behind the prompt, or when a thinking budget needs room above it. It returns the
// thinking budget that fits beside the answer, which is what the request must
// then carry.
//
// THE THINKING BUDGET BENDS TO THE WINDOW; IT NEVER REFUSES A REQUEST. The
// xhigh rung asks for 32,000 tokens of thinking, sized for a 200k window, and
// reserving all of it made a first message on a 32k window "too long" with
// nothing in the conversation to compact (2026-09-28). So the budget shrinks
// to the room the prompt leaves, and a request is refused only when the prompt
// does not leave room for a short answer — the one case compaction can fix.
func (c *Client) budgetWire(request *ai.Request, knobs callKnobs, messages, tools []json.RawMessage, prefs **providerPrefs, ceiling int, hasCeiling bool, thinking int) (int, bool, int, error) {
	if knobs.contextBudget.Window <= 0 {
		return ceiling, hasCeiling, thinking, nil
	}
	model := c.modelFor(request)
	window, stated := c.servingWindowStated(model, *prefs, knobs.contextBudget.Window, len(tools) > 0)
	weight := 0
	for _, message := range messages {
		weight += len(message)
	}
	for _, tool := range tools {
		weight += len(tool)
	}
	// Base64 bytes are transport, not input tokens. The image allowance matches
	// the conversation estimator; the safety reserve covers template overhead.
	for _, message := range request.Messages {
		for _, part := range message.Content {
			if part.ImageURL != nil {
				weight += 4000 - len(part.ImageURL.URL)
			}
		}
	}
	prompt := max((weight+3)/4, knobs.contextBudget.PromptFloor)
	answer := minimumContextAnswer
	if hasCeiling {
		answer = min(answer, ceiling)
	}
	if !knobs.noProvider && !knobs.relaxed.has(relaxEndpointFilter) &&
		window-ContextSafetyTokens(window)-prompt < min(answer, max(1, window/8)) {
		*prefs = c.contextPreferences(model, *prefs, knobs.contextBudget.Window, prompt, answer, len(tools) > 0)
		window, stated = c.servingWindowStated(model, *prefs, knobs.contextBudget.Window, len(tools) > 0)
	}
	if !hasCeiling {
		ceiling = min(knobs.contextBudget.Reserve, window/4)
		if ceiling <= 0 {
			ceiling = window / 4
		}
	}
	room := window - ContextSafetyTokens(window) - prompt
	// A useful answer still needs room after thinking. An explicit tiny answer
	// is allowed, but an ordinary turn cannot be squeezed to a single token.
	floor := min(ceiling, min(minimumContextAnswer, max(1, window/8)))
	if thinking > 0 {
		answer := min(1024, max(1, window/16))
		if thinking > room-answer {
			thinking = room - answer
		}
		if thinking < minimumContextThinking {
			thinking = 0
		} else {
			floor = max(floor, thinking+answer)
		}
	}
	if room < floor {
		return 0, false, 0, &APIError{Status: http.StatusBadRequest, Code: overflowCode, Overflow: true, Local: true,
			ContextLimit: window, InputTokens: prompt, OutputTokens: floor,
			Message: fmt.Sprintf("context needs shortening before sending: about %d input tokens plus a %d-token answer and %d safety tokens exceed the %d-token window; compact the conversation or choose a larger-context model", prompt, floor, ContextSafetyTokens(window), window)}
	}
	// A NORMAL SHORT REQUEST LEAVES THE ENDPOINT ITS OWN COMPLETION DEFAULT,
	// as it did before the budget existed: an unasked ceiling is a routing
	// filter at the router and can exclude an endpoint whose completion cap is
	// lower. The ceiling is sent when it does work — a caller's own, a thinking
	// budget that needs room above it, a window too small for the ordinary
	// answer, or a window an endpoint stated when it refused a request whose
	// default answer did not fit behind the prompt.
	return min(max(ceiling, floor), room), hasCeiling || thinking > 0 || stated || room < ceiling, thinking, nil
}

var contextLimitPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)maximum input length\s*([0-9][0-9,]*)`),
	regexp.MustCompile(`(?i)maximum context (?:length|window)(?: is| of|:)\s*([0-9][0-9,]*)`),
	regexp.MustCompile(`(?i)(?:context length|context window|context limit)\s*[:=]\s*([0-9][0-9,]*)`),
}
var inputLimitPattern = regexp.MustCompile(`(?i)(?:prompt contains (?:at least )?|input_tokens[^0-9]{1,12}|requested input length\s*)([0-9][0-9,]*)`)
var outputLimitPattern = regexp.MustCompile(`(?i)(?:requested |max_tokens[^0-9]{1,12})([0-9][0-9,]*)(?: output tokens)?`)
var anthropicLimitPattern = regexp.MustCompile(`(?i)prompt is too long:\s*([0-9][0-9,]*) tokens\s*>\s*([0-9][0-9,]*)`)

func tokenNumber(text string) int {
	number, err := strconv.Atoi(strings.ReplaceAll(text, ",", ""))
	if err != nil || number <= 0 {
		return 0
	}
	return number
}

// readContextLimit extracts optional evidence AFTER overflow classification.
// Missing or changed prose never prevents recovery, and no guessed input count
// is promoted to a durable context-window fact.
func readContextLimit(failure *APIError) {
	if failure == nil || !failure.Overflow {
		return
	}
	said := failure.Message + "\n" + failure.Raw
	for _, pattern := range contextLimitPatterns {
		if match := pattern.FindStringSubmatch(said); len(match) > 1 {
			failure.ContextLimit = tokenNumber(match[1])
			break
		}
	}
	if match := inputLimitPattern.FindStringSubmatch(said); len(match) > 1 {
		failure.InputTokens = tokenNumber(match[1])
	}
	if match := outputLimitPattern.FindStringSubmatch(said); len(match) > 1 {
		failure.OutputTokens = tokenNumber(match[1])
	}
	if match := anthropicLimitPattern.FindStringSubmatch(said); len(match) > 2 {
		failure.InputTokens = tokenNumber(match[1])
		failure.ContextLimit = tokenNumber(match[2])
	}
}

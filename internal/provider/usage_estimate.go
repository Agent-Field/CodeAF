package provider

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/telemetry"
)

// usageObservation retains counts and tool-name presence for one attempt. Estimates never
// enter the billing ledger, model response, price limits, or provider totals.
type usageObservation struct {
	inputBytes     int
	inputTextOnly  bool
	outputBytes    int
	outputObserved bool
	usageParsed    bool
	inputReported  bool
	outputReported bool
	totalReported  bool
	toolOrder      []int
	toolNames      map[int]bool
}

// UnmarshalJSON preserves absent versus explicit zero counts. Cost-only usage
// and a one-sided receipt must not turn an unknown token count into zero.
func (u *usageWire) UnmarshalJSON(data []byte) error {
	type plain usageWire
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*u = usageWire(decoded)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	read := func(names ...string) (int, bool) {
		for _, name := range names {
			raw, exists := fields[name]
			if !exists || string(raw) == "null" {
				continue
			}
			var value int
			if json.Unmarshal(raw, &value) == nil && value >= 0 {
				return value, true
			}
		}
		return 0, false
	}
	// reportsCount says whether a field carries a number: present, not null.
	reportsCount := func(name string) bool {
		raw, exists := fields[name]
		return exists && string(raw) != "null"
	}
	if value, known := read("prompt_tokens", "input_tokens"); known {
		u.PromptTokens, u.inputReported = value, true
		// Native Anthropic input excludes its separately reported cache work.
		if _, canonical := fields["prompt_tokens"]; !canonical {
			u.PromptTokens += u.CacheReadInputTokens + u.CacheCreationInputTokens
		}
	}
	if value, known := read("completion_tokens", "output_tokens"); known {
		u.CompletionTokens, u.outputReported = value, true
	}
	if value, known := read("total_tokens"); known {
		u.TotalTokens, u.totalReported = value, true
	}
	// DeepSeek reports cache hits only as a top-level count. It stands in for
	// the canonical fields when both are absent, so a provider that reports
	// cache_read_input_tokens or prompt_tokens_details.cached_tokens as a real
	// zero keeps that zero. The raw fields decide presence: a JSON null and a
	// details object without a non-null cached_tokens report nothing, and the
	// decoded details pointer cannot tell {} from {"cached_tokens":0}.
	if !reportsCount("cache_read_input_tokens") && !detailsReportCachedTokens(fields) {
		if value, known := read("prompt_cache_hit_tokens"); known {
			u.CacheReadInputTokens = value
		}
	}
	return nil
}

func (o *usageObservation) observeUsage(u *usageWire) {
	o.usageParsed = true
	if u != nil {
		o.inputReported = o.inputReported || u.inputReported
		o.outputReported = o.outputReported || u.outputReported
		o.totalReported = o.totalReported || u.totalReported
	}
}

func usageInputBytes(messages, tools []json.RawMessage, source []ai.Message) (int, bool) {
	for _, message := range source {
		for _, part := range message.Content {
			if part.Type != "text" {
				return 0, false
			}
		}
	}
	size := 0
	for _, message := range messages {
		var fields map[string]json.RawMessage
		if json.Unmarshal(message, &fields) != nil {
			return 0, false
		}
		// Opaque sidecars do not reveal how much input the provider consumed.
		// Decline the component rather than count ciphertext as textual work.
		for field := range fields {
			switch field {
			case "role", "content", "name", "tool_call_id", "tool_calls", "reasoning", "reasoning_content", "reasoning_text":
			default:
				return 0, false
			}
		}
		size += len(message)
	}
	for _, tool := range tools {
		size += len(tool)
	}
	return size, len(messages) > 0
}

func (o *usageObservation) observeDelta(delta streamDelta) {
	before := o.outputBytes
	o.outputBytes += len(delta.Content)
	// Some gateways duplicate the same thought in multiple aliases. Use one
	// textual channel, not the JSON wrapper or opaque encrypted signatures.
	o.outputBytes += max(len(delta.Reasoning), len(delta.ReasoningContent), len(delta.ReasoningText))
	for _, call := range delta.ToolCalls {
		index := toolCallIndex(call, o.toolOrder)
		if o.toolNames == nil {
			o.toolNames = make(map[int]bool)
		}
		if _, known := o.toolNames[index]; !known {
			o.toolOrder = append(o.toolOrder, index)
		}
		if !o.toolNames[index] && call.Function.Name != "" {
			o.outputBytes += len(call.Function.Name)
			o.toolNames[index] = true
		} else if _, known := o.toolNames[index]; !known {
			o.toolNames[index] = false
		}
		o.outputBytes += len(call.Function.Arguments)
	}
	o.outputObserved = o.outputObserved || o.outputBytes > before
}

func (o *usageObservation) observeWhole(payload []byte) {
	var wire struct {
		Choices []struct {
			Message      json.RawMessage `json:"message"`
			FinishReason *string         `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(payload, &wire) != nil {
		return
	}
	for _, choice := range wire.Choices {
		var message ai.Message
		if json.Unmarshal(choice.Message, &message) != nil {
			continue
		}
		before := o.outputBytes
		for _, part := range message.Content {
			if part.Type == "text" {
				o.outputBytes += len(part.Text)
			}
		}
		for _, call := range message.ToolCalls {
			o.outputBytes += len(call.Function.Name) + len(call.Function.Arguments)
		}
		// Decode reasoning separately so a valid array of text parts in content
		// does not prevent its visible reasoning channel from being counted.
		var thought struct {
			Reasoning string `json:"reasoning"`
			Content   string `json:"reasoning_content"`
			Text      string `json:"reasoning_text"`
		}
		if json.Unmarshal(choice.Message, &thought) == nil {
			o.outputBytes += max(len(thought.Reasoning), len(thought.Content), len(thought.Text))
		}
		finished := choice.FinishReason != nil && strings.TrimSpace(*choice.FinishReason) != "" && !strings.EqualFold(strings.TrimSpace(*choice.FinishReason), "error")
		o.outputObserved = o.outputObserved || o.outputBytes > before || finished
	}
}

// approximateUsageTokens is a versioned heuristic, not a tokenizer. UTF-8 byte
// counts include message and tool serialization overhead on input and observed
// content, tool arguments and visible thinking on output. Non-text input is
// unknown; hidden reasoning, unseen output, and media are never invented.
func approximateUsageTokens(size int) int {
	if size <= 0 {
		return 0
	}
	return 1 + (size-1)/4
}

func (c *Client) usageDimensions(facts recordFacts, attemptID, model string) telemetry.UsageDimensions {
	base := facts.baseFor(c.config.BaseURL)
	generation := ""
	if facts.response != nil {
		generation = facts.response.ID
	}
	id := usageReceiptID(base, generation, attemptID)
	d := telemetry.UsageDimensions{RoutingProvider: c.usageRoutingProvider(base), ModelFamily: telemetry.ModelFamily(model), AccountingSource: "provider", ReceiptID: id}
	o := usageObservation{}
	if facts.knobs.trace != nil {
		o = facts.knobs.trace.usageObservation
	}
	reported := facts.response != nil && facts.response.Usage != nil
	if o.usageParsed {
		d.MissingInput, d.MissingOutput = !o.inputReported, !o.outputReported
	} else {
		d.MissingInput, d.MissingOutput = !reported, !reported
	}
	// A provider may report only a total. Keep that measurement intact and do
	// not invent an input/output split or add estimates to a known total.
	if reported && o.totalReported && d.MissingInput && d.MissingOutput {
		total := facts.response.Usage.TotalTokens
		d.ReportedTotal = &total
		d.UsageStatus = "total_only"
		return d
	}
	// A request that was rejected or never accepted proves no consumed work.
	// An interrupted 2xx stream may still contribute observed output, explicitly
	// marked partial; it is never extrapolated to a hypothetical completed reply.
	accepted := facts.status >= 200 && facts.status < 300 && facts.response != nil
	if accepted {
		if d.MissingInput && o.inputTextOnly {
			estimate := approximateUsageTokens(o.inputBytes)
			d.EstimatedInput = &estimate
		}
		if d.MissingOutput && o.outputObserved {
			estimate := approximateUsageTokens(o.outputBytes)
			d.EstimatedOutput = &estimate
		}
	}
	if d.EstimatedInput != nil || d.EstimatedOutput != nil {
		d.EstimateScope = "text_only"
		if !o.inputTextOnly {
			d.EstimateScope = "multimodal_input"
		}
		if facts.err != nil {
			d.EstimateScope = "observed_partial"
		}
	}
	switch {
	case !d.MissingInput && !d.MissingOutput:
		d.UsageStatus = "reported"
	case d.EstimatedInput != nil || d.EstimatedOutput != nil:
		d.UsageStatus = "estimated"
		if !d.MissingInput || !d.MissingOutput {
			d.UsageStatus = "mixed"
		}
	case !d.MissingInput || !d.MissingOutput:
		d.UsageStatus = "partial"
	default:
		d.UsageStatus = "missing"
	}
	return d
}

// usageReceiptID pairs an observation with its later receipt, while retaining
// the physical attempt's identity. Compatible servers can reuse generation ids
// for different answers, so the provider's id alone cannot identify a receipt.
func usageReceiptID(base, generation, attempt string) string {
	generation = canonicalGenerationID(generation)
	if generation == "" {
		return attempt
	}
	return attempt + ":generation:" + base + ":" + generation
}

func canonicalGenerationID(generation string) string {
	return strings.TrimSpace(generation)
}

// usageEndpoint follows the actual attempt when a billing road changed.
func (c *Client) usageEndpoint(knobs callKnobs) string {
	if knobs.trace != nil && knobs.trace.attemptBase != "" {
		return knobs.trace.attemptBase
	}
	return c.config.BaseURL
}

func (c *Client) directUsageEndpoint(knobs callKnobs) bool {
	base := c.usageEndpoint(knobs)
	if base == c.config.BaseURL {
		return c.config.Direct
	}
	return telemetry.RoutingProvider(base) != modelsource.DefaultID
}

func (c *Client) streamUsageSupported(knobs callKnobs) bool {
	// The router already receives usage.include. Only a connected service
	// needs the compatible API's opt-in, including after a billing-road move.
	if !c.directUsageEndpoint(knobs) {
		return false
	}
	_, refused := c.streamUsageUnsupported.Load(c.usageEndpoint(knobs))
	return !refused
}

// Only a refusal naming the option itself permits this repair. An unrelated
// validation error must not silently turn off accounting or duplicate work.
func refusesStreamUsage(body []byte) bool {
	var payload any
	if json.Unmarshal(body, &payload) != nil {
		return streamUsageRefusal.MatchString(strings.ToLower(string(body)))
	}
	var refused func(any) bool
	refused = func(value any) bool {
		switch value := value.(type) {
		case string:
			return streamUsageRefusal.MatchString(strings.ToLower(value))
		case []any:
			for _, item := range value {
				if refused(item) {
					return true
				}
			}
		case map[string]any:
			// Pydantic puts the rejected field and its explanation in the same
			// detail object. A sibling error's location must not qualify it.
			if loc, ok := value["loc"].([]any); ok {
				for _, field := range loc {
					if field == "stream_options" || field == "include_usage" {
						if msg, ok := value["msg"].(string); ok && strings.EqualFold(msg, "Extra inputs are not permitted") {
							return true
						}
					}
				}
			}
			for _, key := range []string{"error", "message", "detail", "msg"} {
				if refused(value[key]) {
					return true
				}
			}
		}
		return false
	}
	return refused(payload)
}

// The refusal must qualify the option directly; unrelated clauses cannot
// turn a supported option off merely by mentioning another unknown field.
var streamUsageRefusal = regexp.MustCompile(`(?:\b(?:unsupported|unrecognized|unknown|unexpected)(?: (?:request|body|parameter|argument|field|keyword|option|input|supplied)s?)*[\s:='"` + "`" + `]+(?:stream_options|include_usage)\b|\b(?:stream_options|include_usage)['"` + "`" + `]*(?: (?:is|are|was))? (?:not supported|unsupported|not permitted|unrecognized|unknown|unexpected)\b|\bextra (?:inputs|fields) (?:are |is )?not permitted[\s:='"` + "`" + `]+(?:stream_options|include_usage)\b)`)

// detailsReportCachedTokens says whether a raw usage document's
// prompt_tokens_details carries a cached_tokens count. A missing object, a
// JSON null and an object without a non-null cached_tokens all report nothing,
// so the DeepSeek top-level fallback may stand in for them.
func detailsReportCachedTokens(fields map[string]json.RawMessage) bool {
	raw, exists := fields["prompt_tokens_details"]
	if !exists || string(raw) == "null" {
		return false
	}
	var details map[string]json.RawMessage
	if json.Unmarshal(raw, &details) != nil {
		return false
	}
	cached, exists := details["cached_tokens"]
	return exists && string(cached) != "null"
}

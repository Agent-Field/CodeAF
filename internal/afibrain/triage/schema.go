package triage

import (
	"encoding/json"
	"strings"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// SchemaName names the structured-output schema on the wire.
const SchemaName = "afi_triage"

// CloseResolved is the one close a triage answer may propose.
const CloseResolved = "resolved"

// Kinds the model may answer besides the registered Topic kinds.
const (
	KindFYI   = "fyi"
	KindNoise = "noise"
)

// Result is the model's raw proposal, exactly as the schema asks for it.
// Nothing reads it before Dispose checks it.
type Result struct {
	Kind        string         `json:"kind"`
	NeedsYou    bool           `json:"needs_you"`
	Noise       bool           `json:"noise"`
	Importance  int            `json:"importance"`
	Deadline    *string        `json:"deadline"`
	Expires     *string        `json:"expires"`
	Commitment  *ResultPromise `json:"commitment"`
	Topic       ResultTopic    `json:"topic"`
	Facts       []ResultFact   `json:"facts"`
	Question    *string        `json:"question"`
	Options     []string       `json:"options"`
	Recommended string         `json:"recommended"`
	// ClosesOn names the options that finish the case once chosen
	// (absent in older cassettes: every answer leads to more work).
	ClosesOn []string    `json:"closes_on"`
	WatchIDs []string    `json:"watch_ids"`
	Reopen   bool        `json:"reopen"`
	Next     *ResultNext `json:"next"`
	// Close proposes closing the thread: "resolved" or null (absent in
	// older cassettes); CloseReason says why in a few words.
	Close       *string `json:"close"`
	CloseReason string  `json:"close_reason"`
	Confidence  float64 `json:"confidence"`
}

// ResultNext is the thread's next step and whose it is: "me" (the person),
// "afi", or an "@handle" the thread now waits on. dueAt keeps the recorded
// cassettes' spelling.
type ResultNext struct {
	Step  string  `json:"step"`
	Owner string  `json:"owner"`
	DueAt *string `json:"dueAt"`
}

// ResultPromise is a commitment the model read in the signal.
type ResultPromise struct {
	By   string  `json:"by"`
	To   string  `json:"to"`
	What string  `json:"what"`
	Due  *string `json:"due"`
}

// ResultTopic is the Topic the model thinks this signal belongs to.
type ResultTopic struct {
	Key   string  `json:"key"`
	Title string  `json:"title"`
	Match *string `json:"match"`
	// Channel is the case's one-word area from the starter channel names
	// (hiring, health, customers…), optional.
	Channel string `json:"channel,omitempty"`
}

// ResultFact is one proposed slot value.
type ResultFact struct {
	Slot       string  `json:"slot"`
	Value      string  `json:"value"`
	ValidTo    *string `json:"valid_to,omitempty"`
	Confidence float64 `json:"confidence"`
}

// Schema is the JSON Schema for Result. The kind enum is the registry's kinds
// plus fyi and noise. It is sent unstrict: Dispose checks every field anyway.
func Schema(reg *ab.Registry) json.RawMessage {
	kinds := []string{}
	for _, k := range reg.Kinds() {
		kinds = append(kinds, string(k.Name))
	}
	kinds = append(kinds, KindFYI, KindNoise)
	str := map[string]any{"type": "string"}
	nullableTime := map[string]any{"type": []string{"string", "null"}, "description": "RFC3339 or null"}
	nullableStr := map[string]any{"type": []string{"string", "null"}}
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"kind", "needs_you", "noise", "importance", "topic", "facts", "confidence"},
		"properties": map[string]any{
			"kind":       map[string]any{"type": "string", "enum": kinds},
			"needs_you":  map[string]any{"type": "boolean"},
			"noise":      map[string]any{"type": "boolean"},
			"importance": map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
			"deadline":   nullableTime,
			"expires":    nullableTime,
			"commitment": map[string]any{
				"type":                 []string{"object", "null"},
				"additionalProperties": false,
				"required":             []string{"by", "to", "what"},
				"properties":           map[string]any{"by": str, "to": str, "what": str, "due": nullableTime},
			},
			"topic": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"key", "title", "match"},
				"properties": map[string]any{
					"key":   str,
					"title": map[string]any{"type": "string", "description": "noun phrase, at most 6 words"},
					"match": map[string]any{"type": []string{"string", "null"}, "description": "id of an open topic this updates, or null"},
					"channel": map[string]any{"type": "string",
						"description": "the case's area, one word from: " + strings.Join(ab.StarterChannels, ", ") + "; omit when none fits"},
				},
			},
			"facts": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"slot", "value", "confidence"},
					"properties": map[string]any{
						"slot": str, "value": str, "valid_to": nullableTime,
						"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					},
				},
			},
			"question":    nullableStr,
			"options":     map[string]any{"type": "array", "items": str, "maxItems": MaxOptions},
			"recommended": str,
			"closes_on": map[string]any{"type": "array", "items": str, "maxItems": MaxOptions,
				"description": "the options that, once chosen, finish the case with nothing left to do; [] when every answer leads to more work"},
			"watch_ids": map[string]any{"type": "array", "items": str},
			"reopen":    map[string]any{"type": "boolean"},
			"next": map[string]any{
				"type":                 []string{"object", "null"},
				"additionalProperties": false,
				"properties": map[string]any{
					"step":  str,
					"owner": map[string]any{"type": "string", "description": `"me", "afi", or "@handle" of who owes the step`},
					"dueAt": nullableTime,
				},
			},
			"close": map[string]any{"type": []string{"string", "null"}, "enum": []any{CloseResolved, nil},
				"description": `"resolved" when this signal finishes the thread (the work is done, the receipt is filed), else null`},
			"close_reason": map[string]any{"type": "string", "description": "why it is done, a few words"},
			"confidence":   map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		},
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		panic(err) // a static value; cannot fail
	}
	return raw
}

package provider

import (
	"bytes"
	"encoding/json"
	"strings"
)

// JoinReasoningDetails captures streamed fragments without interpreting them.
// Assembly happens once at snapshot, rather than reparsing growing reasoning
// text on every token. Raw elements preserve unknown fields and opaque blocks.
func JoinReasoningDetails(current, next json.RawMessage) json.RawMessage {
	next = bytes.TrimSpace(next)
	if len(next) < 2 || next[0] != '[' || next[len(next)-1] != ']' {
		return current
	}
	if len(current) == 0 {
		return append(json.RawMessage(nil), next...)
	}
	current = bytes.TrimSpace(current)
	if len(current) < 2 || current[0] != '[' || current[len(current)-1] != ']' {
		return append(json.RawMessage(nil), next...)
	}
	left := bytes.TrimSpace(current[1 : len(current)-1])
	right := bytes.TrimSpace(next[1 : len(next)-1])
	joined := make([]byte, 0, len(left)+len(right)+3)
	joined = append(joined, '[')
	joined = append(joined, left...)
	if len(left) > 0 && len(right) > 0 {
		joined = append(joined, ',')
	}
	joined = append(joined, right...)
	joined = append(joined, ']')
	return joined
}

// AssembleReasoningDetails joins streamed text/summary fragments once, at the
// completed assistant boundary. CRITICAL: transport chunks are not separate
// reasoning blocks; replay must preserve the completed block across tool calls.
// OpenRouter's client does the same before replay:
// https://github.com/OpenRouterTeam/ai-sdk-provider/blob/main/src/chat/index.ts
// Explicit identity changes remain boundaries. Opaque blocks stay byte-identical.
func AssembleReasoningDetails(raw json.RawMessage) json.RawMessage {
	var fragments []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &fragments) != nil {
		return append(json.RawMessage(nil), raw...)
	}
	out := []byte{'['}
	var pending json.RawMessage
	var metadata map[string]json.RawMessage
	var field string
	var text strings.Builder
	merged := false
	flush := func() {
		if pending == nil {
			return
		}
		if merged {
			metadata[field], _ = json.Marshal(text.String())
			pending, _ = json.Marshal(metadata)
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(out, pending...)
	}
	for _, fragment := range fragments {
		var next map[string]json.RawMessage
		_ = json.Unmarshal(fragment, &next)
		var kind string
		_ = json.Unmarshal(next["type"], &kind)
		nextField := ""
		switch kind {
		case "reasoning.text":
			nextField = "text"
		case "reasoning.summary":
			nextField = "summary"
		}
		var delta string
		if value, present := next[nextField]; present && json.Unmarshal(value, &delta) != nil {
			nextField = ""
		}
		compatible := field != "" && field == nextField
		for key, value := range next {
			if key == "signature" && (string(metadata[key]) == "null" || string(value) == "null") {
				continue
			}
			if old, present := metadata[key]; key != field && present && !bytes.Equal(bytes.TrimSpace(old), bytes.TrimSpace(value)) {
				compatible = false
			}
		}
		if compatible {
			for key, value := range next {
				if key != "signature" || string(value) != "null" || len(metadata[key]) == 0 {
					metadata[key] = value
				}
			}
			text.WriteString(delta)
			merged = true
			continue
		}
		flush()
		pending, metadata, field, merged = fragment, next, nextField, false
		text.Reset()
		text.WriteString(delta)
	}
	flush()
	return append(out, ']')
}

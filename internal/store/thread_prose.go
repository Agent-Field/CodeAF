package store

import (
	"database/sql/driver"
	"encoding/json"
	"strings"

	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("conversation_prose", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		role, _ := args[0].(string)
		body, _ := args[1].(string)
		return conversationProse(Role(role), body), nil
	})
}

func conversationProse(role Role, body string) string {
	if role != RoleUser && role != RoleAgent {
		return ""
	}
	if strings.HasPrefix(body, "[full text · ") {
		if _, prose, ok := strings.Cut(body, "\n\n"); ok {
			body = prose
		}
	}
	body = strings.TrimSpace(body)
	if strings.HasPrefix(body, "[tool call: ") {
		return ""
	}
	var words strings.Builder
	for body != "" {
		start := strings.IndexAny(body, "[{\u0060~")
		if start < 0 {
			words.WriteString(body)
			break
		}
		words.WriteString(body[:start])
		body = body[start:]
		if body[0] == '[' || body[0] == '{' {
			decoder := json.NewDecoder(strings.NewReader(body))
			var value json.RawMessage
			if decoder.Decode(&value) == nil {
				end := int(decoder.InputOffset())
				if end == len(body) || body[end] != '(' { // A numeric Markdown link label.
					body = body[end:]
					continue
				}
			}
		} else if fence, rest, ok := quotedMarkdown(body); ok {
			if !structuredFence(fence) {
				words.WriteString(fence)
			}
			body = rest
			continue
		}
		words.WriteByte(body[0])
		body = body[1:]
	}
	return strings.TrimSpace(words.String())
}

// Keep formatted code as prose unless the whole value is a structured payload.
func quotedMarkdown(body string) (quoted, rest string, ok bool) {
	width := len(body) - len(strings.TrimLeft(body, body[:1]))
	marker := body[:width]
	if end := strings.Index(body[width:], marker); end >= 0 {
		end += 2 * width
		return body[:end], body[end:], true
	}
	if width >= 3 {
		return body, "", true
	}
	return "", body, false
}

func structuredFence(text string) bool {
	marker := text[:len(text)-len(strings.TrimLeft(text, text[:1]))]
	content := strings.TrimSuffix(strings.TrimPrefix(text, marker), marker)
	if len(marker) >= 3 {
		label, rest, _ := strings.Cut(content, "\n")
		if strings.TrimSpace(label) == "workaf-do" {
			return true
		}
		content = rest
	}
	content = strings.TrimSpace(content)
	return (strings.HasPrefix(content, "{") || strings.HasPrefix(content, "[")) && json.Valid([]byte(content))
}

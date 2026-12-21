package provider

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

const toolHistoryArgumentLimit = 512

// readableToolHistory carries completed calls as ordinary conversation text
// when an endpoint cannot accept the tool protocol. It leaves every original
// content part in place and only clips long arguments, which are a description
// of an earlier call rather than the result of that call.
func readableToolHistory(messages []ai.Message) []ai.Message {
	var rewritten []ai.Message
	names := make(map[string]string)
	for index, message := range messages {
		if len(message.ToolCalls) == 0 && message.Role != "tool" {
			continue
		}
		if rewritten == nil {
			rewritten = append([]ai.Message(nil), messages...)
		}
		message.Content = append([]ai.ContentPart(nil), message.Content...)
		if message.Role == "tool" {
			name := names[message.ToolCallID]
			if name == "" {
				name = "earlier call"
			}
			message.Role = "user"
			message.Content = append([]ai.ContentPart{{Type: "text", Text: fmt.Sprintf("Result from %s (%s):\n", name, message.ToolCallID)}}, message.Content...)
			message.ToolCallID = ""
		} else {
			var lines strings.Builder
			for _, call := range message.ToolCalls {
				names[call.ID] = call.Function.Name
				arguments := call.Function.Arguments
				// The limit is in bytes, cut back to the start of a character so a
				// clipped argument is never a broken one.
				if len(arguments) > toolHistoryArgumentLimit {
					cut := toolHistoryArgumentLimit
					for cut > 0 && !utf8.RuneStart(arguments[cut]) {
						cut--
					}
					arguments = arguments[:cut] + "…"
				}
				fmt.Fprintf(&lines, "\nCalled %s (%s) with %s", call.Function.Name, call.ID, arguments)
			}
			message.Content = append(message.Content, ai.ContentPart{Type: "text", Text: lines.String()})
			message.ToolCalls = nil
		}
		rewritten[index] = message
	}
	if rewritten == nil {
		return messages
	}
	return rewritten
}

// groupToolResults keeps task notifications from splitting a tool batch on
// endpoints that require immediate replies. Only user and tool rows move, so
// assistant indexes (including their reasoning) and the journal stay intact.
func groupToolResults(messages []ai.Message) []ai.Message {
	var out []ai.Message
	for i, message := range messages {
		n := len(message.ToolCalls)
		if message.Role != "assistant" || n == 0 {
			continue
		}
		start := i + 1
		end, results := start, 0
		for end < len(messages) && results < n {
			role := messages[end].Role
			if role != "user" && role != "tool" {
				break
			}
			if role == "tool" {
				results++
			}
			end++
		}
		if results != n || end == start+n {
			continue
		}
		batch := messages[start:end]
		if !matchesToolBatch(message.ToolCalls, batch) {
			continue
		}
		if out == nil {
			out = append([]ai.Message(nil), messages...)
		}
		tool, user := start, start+n
		for _, row := range batch {
			if row.Role == "tool" {
				out[tool] = row
				tool++
			} else {
				out[user] = row
				user++
			}
		}
	}
	if out == nil {
		return messages
	}
	return out
}

// Never move a result on the strength of its position alone.
func matchesToolBatch(calls []ai.ToolCall, batch []ai.Message) bool {
	pending := make(map[string]bool, len(calls))
	for _, call := range calls {
		if call.ID == "" || pending[call.ID] {
			return false
		}
		pending[call.ID] = true
	}
	for _, row := range batch {
		if row.Role != "tool" {
			continue
		}
		if !pending[row.ToolCallID] {
			return false
		}
		delete(pending, row.ToolCallID)
	}
	return len(pending) == 0
}

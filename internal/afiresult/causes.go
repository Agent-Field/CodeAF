package afiresult

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

var (
	mailKeys     = []string{"message_id", "message_ids", "messageId", "messageIds", "id", "ids", "thread_id", "thread_ids", "threadId"}
	calendarKeys = []string{"event_id", "event_ids", "eventId"}
)

// CausesOf returns the source items a tool call acted on, read from its
// arguments: mail message and thread ids, calendar event ids, a Slack channel
// and message time, a factory job, or an explicit cause argument. The result is
// deduplicated, holds only valid cause ids and is nil when there are none.
func CausesOf(tool string, args json.RawMessage) []string {
	var fields map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	if err := dec.Decode(&fields); err != nil || len(fields) == 0 {
		return nil
	}
	var out []string
	add := func(kind, id string) {
		if id == "" {
			return
		}
		if c, ok := Cause(kind + ":" + id); ok {
			out = addCauses(out, c)
		}
	}
	for _, v := range values(fields["cause"]) {
		if c, ok := Cause(v); ok {
			out = addCauses(out, c)
		}
	}
	for _, v := range values(fields["causes"]) {
		if c, ok := Cause(v); ok {
			out = addCauses(out, c)
		}
	}
	name := strings.ToLower(tool)
	if strings.Contains(name, "mail") {
		for _, key := range mailKeys {
			for _, v := range values(fields[key]) {
				add("mail", v)
			}
		}
	}
	if strings.Contains(name, "calendar") {
		for _, key := range calendarKeys {
			for _, v := range values(fields[key]) {
				add("calendar", v)
			}
		}
	}
	if strings.Contains(name, "slack") {
		channel := first(fields["channel"])
		if channel == "" {
			channel = first(fields["channel_id"])
		}
		ts := first(fields["ts"])
		if ts == "" {
			ts = first(fields["thread_ts"])
		}
		if channel != "" && ts != "" {
			add("slack", channel+"/"+ts)
		}
	}
	if factory, job := first(fields["factory"]), first(fields["job"]); factory != "" && job != "" {
		if n, err := strconv.Atoi(job); err == nil && n > 0 {
			add("job", factory+"/"+strconv.Itoa(n))
		}
	}
	return out
}

// values reads a string, a number or a list of them.
func values(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var one any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&one) != nil {
		return nil
	}
	list, ok := one.([]any)
	if !ok {
		list = []any{one}
	}
	var out []string
	for _, v := range list {
		switch v := v.(type) {
		case string:
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		case json.Number:
			out = append(out, v.String())
		}
	}
	return out
}

func first(raw json.RawMessage) string {
	if v := values(raw); len(v) > 0 {
		return v[0]
	}
	return ""
}

// readVerbs name tools that only look: a call to one is never a result.
var readVerbs = map[string]bool{"get": true, "list": true, "search": true, "read": true, "find": true, "fetch": true, "query": true}

// workspaceTools are the coding harness's own tools (internal/seniordev/tool):
// a shell command, a file read or written, a pattern searched. They are how a
// crew works, not something it did for the person: a run that ran ten shell
// commands has no ten results, and a command is never shown as one (owner,
// 2026-12-04: "Afi also handled 10 things quietly" listed raw git commands).
var workspaceTools = map[string]bool{
	"bash": true, "read": true, "glob": true, "grep": true, "edit": true, "write": true,
	"webfetch": true, "websearch": true, "apply_patch": true, "question": true, "submit": true,
}

// Acting reports whether a tool, by its name, can change something for the
// person. A name with a reading verb in it (get, list, search, read, find,
// fetch, query) only looks, and the coding harness's own tools are the work's
// machinery, never a result.
func Acting(tool string) bool {
	if strings.TrimSpace(tool) == "" || workspaceTools[strings.ToLower(strings.TrimSpace(tool))] {
		return false
	}
	for _, word := range nameWords(tool) {
		if readVerbs[word] {
			return false
		}
	}
	return true
}

// nameWords splits a tool name at punctuation and camel case, in lower case.
func nameWords(name string) []string {
	var words []string
	var word []rune
	flush := func() {
		if len(word) > 0 {
			words = append(words, strings.ToLower(string(word)))
			word = word[:0]
		}
	}
	for _, r := range name {
		switch {
		case r >= 'A' && r <= 'Z':
			flush()
			word = append(word, r)
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			word = append(word, r)
		default:
			flush()
		}
	}
	flush()
	return words
}

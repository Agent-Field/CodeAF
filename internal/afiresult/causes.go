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

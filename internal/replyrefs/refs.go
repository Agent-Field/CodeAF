// Package replyrefs resolves reply mentions against successful work tool results.
package replyrefs

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reference names a real row available to the turn that produced the reply.
type Reference struct {
	Kind  string `json:"kind" enum:"task,workstream,file,decision"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

const candidatesMost = 256
const matchesMost = 32

// The references ride a bounded wire line. Allow room for JSON escaping and
// the rest of the frame even when every character of a title needs escaping.
const wireTextMost = 24 << 10

func (r Reference) textBytes() int { return len(r.Kind) + len(r.ID) + len(r.Title) }

// List holds the rows observed by one turn, in observation order.
type List []Reference

// Add folds successful tool observations into the turn's candidates.
func (l *List) Add(rows []Reference) {
	for _, row := range rows {
		found := false
		for i, old := range *l {
			if old.Kind == row.Kind && old.ID == row.ID {
				(*l)[i] = row
				found = true
				break
			}
		}
		if !found && len(*l) < candidatesMost {
			*l = append(*l, row)
		}
	}
}

// Match returns rows explicitly named by id or unique title in this reply.
// A bare title shared by two observed rows does not identify either row.
func (l List) Match(text string) []Reference {
	if len(l) == 0 {
		return nil
	}
	words := strings.ToLower(text)
	counts := make(map[string]int, len(l))
	for _, ref := range l {
		counts[strings.ToLower(ref.Title)]++
	}
	var out []Reference
	bytesLeft := wireTextMost
	for _, ref := range l {
		title := strings.ToLower(ref.Title)
		if (names(text, ref.ID) || counts[title] == 1 && names(words, title)) && ref.textBytes() <= bytesLeft {
			bytesLeft -= ref.textBytes()
			out = append(out, ref)
			if len(out) == matchesMost {
				break
			}
		}
	}
	return out
}

func names(text, token string) bool {
	for offset := 0; offset < len(text); {
		at := strings.Index(text[offset:], token)
		if at < 0 {
			return false
		}
		at += offset
		left, _ := utf8.DecodeLastRuneInString(text[:at])
		right, _ := utf8.DecodeRuneInString(text[at+len(token):])
		if !wordRune(left) && !wordRune(right) {
			return true
		}
		offset = at + len(token)
	}
	return false
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_' || r == '-'
}

type resultRow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Name  string `json:"name"`
	Text  string `json:"text"`
}

// Read accepts only the documented row positions of work tools. Model prose,
// tool arguments, proposed rows and data inside documents cannot add references.
func Read(tool, result string) []Reference {
	var kind string
	switch tool {
	case "work_tasks", "work_task_add", "work_task_do", "ws_tasks", "ws_task_create", "ws_task_update", "ws_task_conflict":
		kind = "task"
	case "work_files", "work_file_read", "ws_files", "ws_file_read", "ws_file_create":
		kind = "file"
	case "work_workstreams":
		kind = "workstream"
	case "ws_decisions":
		kind = "decision"
	default:
		return nil
	}
	if len(result) > 1<<20 {
		return nil
	}
	var data struct {
		resultRow
		Error       json.RawMessage `json:"error"`
		Task        resultRow       `json:"task"`
		File        resultRow       `json:"file"`
		Tasks       []resultRow     `json:"tasks"`
		Files       []resultRow     `json:"files"`
		Added       []resultRow     `json:"added"`
		Decisions   []resultRow     `json:"decisions"`
		Workstreams []resultRow     `json:"workstreams"`
	}
	if err := json.Unmarshal([]byte(result), &data); err != nil || len(data.Error) != 0 {
		return nil
	}
	var rows []resultRow
	switch tool {
	case "work_task_add":
		rows = data.Added
	case "work_tasks", "ws_tasks":
		rows = append(data.Tasks, data.Task)
	case "work_task_do", "ws_task_create", "ws_task_update", "ws_task_conflict":
		rows = []resultRow{data.Task}
	case "work_files", "ws_files":
		rows = data.Files
	case "work_file_read", "ws_file_read":
		rows = []resultRow{data.resultRow}
	case "ws_file_create":
		rows = []resultRow{data.File}
	case "work_workstreams":
		rows = data.Workstreams
	case "ws_decisions":
		rows = data.Decisions
	}
	out := make([]Reference, 0, min(len(rows), candidatesMost))
	bytesLeft := wireTextMost
	for _, row := range rows {
		title := row.Title
		switch kind {
		case "workstream", "file":
			title = row.Name
		case "decision":
			title = row.Text
		}
		title = strings.TrimSpace(title)
		if row.ID == "" || len(row.ID) > 512 || strings.ContainsFunc(row.ID, func(r rune) bool {
			return unicode.IsControl(r) || unicode.IsSpace(r)
		}) || title == "" || len(title) > 1024 {
			continue
		}
		ref := Reference{Kind: kind, ID: row.ID, Title: title}
		if ref.textBytes() > bytesLeft {
			continue
		}
		bytesLeft -= ref.textBytes()
		out = append(out, ref)
		if len(out) == candidatesMost {
			break
		}
	}
	return out
}

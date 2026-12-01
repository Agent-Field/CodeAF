// Package phonefeed pages a caller's freshly authorized view and compares it
// with a bounded, opaque cursor. The caller owns authorization and source data.
package phonefeed

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	MaxPage    = 20
	maxRows    = 4096
	maxCursors = 64
	cursorTTL  = 15 * time.Minute
)

var (
	ErrCursor   = errors.New("cursor_reset")
	ErrParams   = errors.New("bad_call")
	ErrTooLarge = errors.New("view_too_large")
)

type Ref struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type Choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// BlockRequiresGitHub means the Personal Factory needs a signed-in GitHub identity.
const BlockRequiresGitHub = "requires_github"

type Row struct {
	ID            string     `json:"id"`
	Revision      string     `json:"revision"`
	Kind          string     `json:"kind"`
	Object        Ref        `json:"object"`
	Source        Ref        `json:"source"`
	State         string     `json:"state"`
	Title         string     `json:"title,omitempty"`
	Priority      int        `json:"priority,omitempty"`
	BlockingCount int        `json:"blocking_count,omitempty"`
	Actions       []string   `json:"actions,omitempty"`
	Choices       []Choice   `json:"choices,omitempty"`
	Scopes        []string   `json:"scopes,omitempty"`
	Guards        []string   `json:"guards,omitempty"`
	Evidence      []Ref      `json:"evidence,omitempty"`
	At            time.Time  `json:"at,omitzero"`
	Until         *time.Time `json:"until,omitempty"`
	USD           *float64   `json:"usd,omitempty"`

	// ActionBlocks gives the reason code for an unavailable action.
	ActionBlocks map[string]string `json:"action_blocks,omitempty"`
}

type Params struct {
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type Event struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Row      *Row     `json:"row,omitempty"`
	DeltaUSD *float64 `json:"delta_usd,omitempty"`
}

type Page struct {
	V          int            `json:"v"`
	ServerTime time.Time      `json:"server_time"`
	Counts     map[string]int `json:"counts"`
	Rows       []Row          `json:"rows"`
	Events     []Event        `json:"events"`
	Cursor     string         `json:"cursor"`
	Next       string         `json:"next,omitempty"`
}

type mark struct {
	hash  string
	state string
	usd   *float64
}

type snapshot struct {
	scope  string
	digest string
	at     time.Time
	rows   map[string]mark
}

// Feed retains only row IDs and fingerprints from earlier views. Every page
// is rebuilt under current permissions before it can return any contents.
type Feed struct {
	mu      sync.Mutex
	history map[string]snapshot
}

// Revision returns a stable fingerprint for a wire fact.
func Revision(fact any) string {
	raw, _ := json.Marshal(fact)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// DisplayText bounds a presentation field on whole UTF-8 runes.
func DisplayText(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	for !utf8.RuneStart(value[maxBytes]) {
		maxBytes--
	}
	return value[:maxBytes]
}

func (f *Feed) Read(scope, method string, params Params, rows []Row, now time.Time) (Page, error) {
	if len(rows) > maxRows {
		return Page{}, ErrTooLarge
	}
	if len(params.Cursor) > 120 || params.Limit < 0 || params.Limit > MaxPage {
		return Page{}, ErrParams
	}
	limit := params.Limit
	if limit == 0 {
		limit = MaxPage
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b Row) int { return strings.Compare(a.ID, b.ID) })
	current := snapshot{scope: scope, at: now, rows: make(map[string]mark, len(rows))}
	decisions := []Row{}
	p := Page{V: 1, ServerTime: now.UTC(), Counts: map[string]int{"waiting": 0, "later": 0, "done": 0}, Rows: []Row{}, Events: []Event{}}
	for i, row := range rows {
		if i > 0 && rows[i-1].ID == row.ID {
			return Page{}, ErrParams
		}
		current.rows[row.ID] = mark{Revision(row), row.State, row.USD}
		if row.Kind == "decision" {
			decisions = append(decisions, row)
			p.Counts[row.State]++
		}
	}
	current.digest = Revision(rows)
	f.mu.Lock()
	defer f.mu.Unlock()
	base, target, offset, err := f.resume(scope, method, params.Cursor, current, now)
	if err != nil {
		return Page{}, err
	}
	p.Cursor, err = f.remember(current, base)
	if err != nil {
		return Page{}, err
	}
	if target != "" && target != p.Cursor {
		return Page{}, ErrCursor
	}
	switch method {
	case "needs":
		slices.SortStableFunc(decisions, func(a, b Row) int { return b.Priority - a.Priority })
		if offset > len(decisions) {
			return Page{}, ErrCursor
		}
		end := min(offset+limit, len(decisions))
		p.Rows = decisions[offset:end]
		if end < len(decisions) {
			p.Next = "n." + p.Cursor + "." + strconv.Itoa(end)
		}
	case "changes":
		if base == "" {
			break
		}
		delta := diff(f.history[base].rows, rows, current.rows)
		if offset > len(delta) {
			return Page{}, ErrCursor
		}
		end := min(offset+limit, len(delta))
		p.Events = delta[offset:end]
		if end < len(delta) {
			p.Next = "c." + base + "." + p.Cursor + "." + strconv.Itoa(end)
		}
	default:
		return Page{}, ErrParams
	}
	return p, nil
}

func (f *Feed) resume(scope, method, cursor string, current snapshot, now time.Time) (base, target string, offset int, err error) {
	for token, snap := range f.history {
		if now.Sub(snap.at) > cursorTTL {
			delete(f.history, token)
		}
	}
	if cursor == "" {
		return
	}
	parts := strings.Split(cursor, ".")
	switch {
	case method == "needs" && len(parts) == 3 && parts[0] == "n":
		target = parts[1]
	case method == "changes" && len(parts) == 4 && parts[0] == "c":
		base, target = parts[1], parts[2]
	case method == "changes" && len(parts) == 1:
		base = parts[0]
	default:
		return "", "", 0, ErrCursor
	}
	if len(parts) > 1 {
		offset, err = strconv.Atoi(parts[len(parts)-1])
		if err != nil || offset <= 0 {
			return "", "", 0, ErrCursor
		}
	}
	if base != "" && f.history[base].scope != scope {
		return "", "", 0, ErrCursor
	}
	if target != "" {
		snap := f.history[target]
		if snap.scope != scope || snap.digest != current.digest {
			return "", "", 0, ErrCursor
		}
	}
	return
}

func (f *Feed) remember(current snapshot, baseline string) (string, error) {
	if f.history == nil {
		f.history = map[string]snapshot{}
	}
	oldest := ""
	for token, snap := range f.history {
		if snap.scope == current.scope && snap.digest == current.digest {
			return token, nil
		}
		// Keep the baseline through allocation of the token used by this delta.
		if token != baseline && (oldest == "" || snap.at.Before(f.history[oldest].at)) {
			oldest = token
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	if len(f.history) >= maxCursors {
		delete(f.history, oldest)
	}
	token := hex.EncodeToString(nonce[:])
	f.history[token] = current
	return token, nil
}

func diff(previous map[string]mark, rows []Row, current map[string]mark) []Event {
	out := []Event{}
	for id := range previous {
		if _, ok := current[id]; !ok {
			out = append(out, Event{ID: id, Kind: "removed"})
		}
	}
	for _, row := range rows {
		old, exists := previous[row.ID]
		if old.hash == current[row.ID].hash {
			continue
		}
		kind := "changed"
		switch {
		case row.Kind == "spend":
			kind = "spend"
		case row.Kind == "decision" && !exists && row.State != "done":
			kind = "new_ask"
		case row.State == "merged" && old.state != "merged":
			kind = "merged"
		case row.Kind != "decision" && ((row.State == "done" && old.state != "done") || (row.Kind == "chat" && row.State == "idle" && (old.state == "working" || old.state == "needs_you" || old.state == "starting"))):
			kind = "finished"
		}
		event := Event{ID: row.ID, Kind: kind, Row: &row}
		if kind == "spend" && old.usd != nil && row.USD != nil {
			delta := *row.USD - *old.usd
			event.DeltaUSD = &delta
		}
		out = append(out, event)
	}
	slices.SortFunc(out, func(a, b Event) int { return strings.Compare(a.ID, b.ID) })
	return out
}

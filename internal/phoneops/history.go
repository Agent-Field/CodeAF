package phoneops

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const MaxHistoryPage = 20

var ErrHistoryCursor = errors.New("cursor_reset")

type HistoryParams struct {
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type HistoryRow struct {
	Key     string    `json:"key"`
	Method  string    `json:"method"`
	At      time.Time `json:"at"`
	Kind    string    `json:"kind,omitempty"`
	Subject string    `json:"subject,omitempty"`
	State   string    `json:"state,omitempty"`
	Reason  string    `json:"reason,omitempty"`
}

type HistoryPage struct {
	V    int          `json:"v"`
	Rows []HistoryRow `json:"rows"`
	Next string       `json:"next,omitempty"`
}

func (j Journal) historyDir(scope string) string {
	return filepath.Join(j.Root, "history", hash([]byte(scope)))
}

// Each scope has its own index. The existing key-addressed journal stays
// authoritative for delivery and retains its on-disk format across upgrades.
func (j Journal) rememberReceipt(scope, key, method string) error {
	dir := j.historyDir(scope)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, hash([]byte(key))+".json")
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return write(path, HistoryRow{Key: key, Method: method, At: time.Now().UTC()})
}

func (j Journal) History(scope string, p HistoryParams, allowed func(string) bool) (HistoryPage, error) {
	out := HistoryPage{V: 1, Rows: []HistoryRow{}}
	if p.Limit < 0 || p.Limit > MaxHistoryPage || len(p.Cursor) > 160 {
		return out, ErrHistoryCursor
	}
	if p.Limit == 0 {
		p.Limit = MaxHistoryPage
	}
	dir := j.historyDir(scope)
	dirents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) && p.Cursor == "" {
		return out, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return out, ErrHistoryCursor
	}
	if err != nil {
		return out, err
	}

	cursor := func(row HistoryRow) string {
		return base64.RawURLEncoding.EncodeToString([]byte(hash([]byte(scope+"\x00"+row.Key)) + ":" + row.At.Format(time.RFC3339Nano)))
	}
	rows := make([]HistoryRow, 0, len(dirents))
	for _, entry := range dirents {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return out, err
		}
		var row HistoryRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return out, err
		}
		if allowed == nil || allowed(row.Method) {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b HistoryRow) int {
		if order := b.At.Compare(a.At); order != 0 {
			return order
		}
		return strings.Compare(a.Key, b.Key)
	})
	if p.Cursor != "" {
		i := slices.IndexFunc(rows, func(row HistoryRow) bool { return cursor(row) == p.Cursor })
		if i < 0 {
			return out, ErrHistoryCursor
		}
		rows = rows[i+1:]
	}
	for _, row := range rows {
		result, err := j.Read(scope, row.Key)
		if err != nil {
			return out, err
		}
		if result.State == "waiting" {
			continue
		}
		if len(out.Rows) == p.Limit {
			out.Next = cursor(out.Rows[len(out.Rows)-1])
			break
		}
		row.Kind, row.State, row.Reason, row.Subject = result.Kind, result.State, result.Reason, result.Subject
		// A one-item decision summary shows the decision's outcome.
		if len(result.Items) == 1 {
			row.State, row.Reason = result.Items[0].State, result.Items[0].Reason
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

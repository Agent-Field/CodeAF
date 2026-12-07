// Package sources holds the brain's polling signal sources: Gmail through
// users.history.list and Calendar through events.list with a sync token.
// Each implements afibrain.Source on an *http.Client the host gets from its
// Google connection (connect.Manager.Client), so tokens never pass through
// here. A source never sets scope: the host stamps it at ingest.
package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	ab "github.com/Agent-Field/codeaf/internal/afibrain"
)

// maxResponse bounds one API answer.
const maxResponse = 16 << 20

// StatusError is an API answer that was not 2xx.
type StatusError struct {
	Status int
	What   string
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s: HTTP %d", e.What, e.Status) }

func getJSON(ctx context.Context, client *http.Client, address, what string, into any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if client == nil {
		return fmt.Errorf("%s: no connected account", what)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return &StatusError{Status: resp.StatusCode, What: what}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(into); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func isStatus(err error, status int) bool {
	se, ok := err.(*StatusError)
	return ok && se.Status == status
}

var (
	_ ab.Source = (*GmailSource)(nil)
	_ ab.Source = (*CalendarSource)(nil)
)

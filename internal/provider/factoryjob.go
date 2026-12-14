package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/Agent-Field/codeaf/internal/factory/jobctx"
)

// FactoryJobHeader names the Factory job a model call is made for: the job its
// context names ([jobctx.With]). The organization's Factory runner calls the
// organization's model door with its own service access, so the door cannot
// tell from the credential which job a call belongs to; the runner names it
// here, and the door books the call to that job and holds it to the job's
// budget and caps. Only the door is told.
const FactoryJobHeader = "X-Codeaf-Factory-Job"

// FactoryModelDoorPath is where the organization's model door answers
// (api.FactoryModelPath). The job is named to the door alone, never to a
// provider.
const FactoryModelDoorPath = "/v1/factory/model"

var factoryJobOpener atomic.Pointer[func(context.Context, int) error]

// SetFactoryJobOpener sets what is asked before a call naming a job goes to
// the door: the organization's runner makes sure the door holds the job's
// access, so the call is the job's and is held to its caps. Nil sets none.
func SetFactoryJobOpener(open func(ctx context.Context, job int) error) {
	if open == nil {
		factoryJobOpener.Store(nil)
		return
	}
	factoryJobOpener.Store(&open)
}

// factoryDoorJob is the job a request to the door is for, 0 when it names
// none or does not go to the door.
func factoryDoorJob(request *http.Request) int {
	if !strings.Contains(request.URL.Path, FactoryModelDoorPath+"/") {
		return 0
	}
	return jobctx.Of(request.Context())
}

func applyFactoryJob(request *http.Request) {
	if job := factoryDoorJob(request); job > 0 {
		request.Header.Set(FactoryJobHeader, strconv.Itoa(job))
	}
}

// openFactoryJob asks the opener about a request to the door that names a
// job; its error keeps the call from going out.
func openFactoryJob(request *http.Request) error {
	job := factoryDoorJob(request)
	open := factoryJobOpener.Load()
	if job <= 0 || open == nil {
		return nil
	}
	if err := (*open)(request.Context(), job); err != nil {
		return fmt.Errorf("open factory job %d at the model door: %w", job, err)
	}
	return nil
}

// Only the Factory runner can ask for this contract. The door advertises it
// on the actual endpoint listing used to size the call. A separate POST path
// keeps an older replica from accepting a quoted call as an ordinary one.
const (
	FactoryQuoteHeader        = "X-Codeaf-Factory-Quote"
	FactoryQuoteVersion       = "openrouter-v1"
	FactoryQuotePath          = "/quoted/chat/completions"
	FactoryQuoteBalanceHeader = "X-Codeaf-Factory-Quote-USD"
)

type factoryQuoteBalanceKey struct{}

func (c *Client) factoryQuoteDoor(ctx context.Context) bool {
	u, err := url.Parse(c.config.BaseURL)
	return err == nil && jobctx.Of(ctx) > 0 && strings.TrimSuffix(u.Path, "/") == FactoryModelDoorPath && u.RawQuery == "" && u.Fragment == ""
}

type factoryQuoteTransport struct{ http.RoundTripper }

func (t factoryQuoteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	transport := t.RoundTripper
	if transport == nil {
		transport = http.DefaultTransport
	}
	res, err := transport.RoundTrip(r)
	if err == nil && res != nil && (res.StatusCode != http.StatusOK || res.Header.Get(FactoryQuoteHeader) != FactoryQuoteVersion) {
		res.Body.Close()
		return nil, ErrQuoteUnsupported
	}
	return res, err
}

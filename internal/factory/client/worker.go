package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
)

// ErrNotAttached is a worker credential the factory does not know (it was
// restarted, or never issued it): attach again.
var ErrNotAttached = errors.New("factory worker: credential not known; attach again")

// ErrLeaseGone is a lease the factory no longer holds for this worker: the
// job was stopped, or the lease expired. The worker lets the job go.
var ErrLeaseGone = errors.New("factory worker: the lease is gone")

// ErrLeaseWithdrawn is a retry or manual handover, rather than a person's Stop.
var ErrLeaseWithdrawn = fmt.Errorf("factory worker: execution withdrawn: %w", ErrLeaseGone)

// ErrLeaseStopped is a lease revoked by a person's Stop.
var ErrLeaseStopped = fmt.Errorf("factory worker: stopped by person: %w", ErrLeaseGone)

// Refusal is a request the factory read and refused, in its own sentence, as
// opposed to one that never reached it.
type Refusal struct {
	error
	Status int
	// SignedOut, Forbidden and Missing are the status read once, here, as the
	// facts a caller acts on: the credential is not, or no longer, good (401);
	// the person may not do this (403); the thing, or the route, is not there
	// (404). A caller reads these rather than the number.
	SignedOut, Forbidden, Missing bool
	// Fault is the server failing (5xx) rather than refusing: the same call
	// may be taken when it is sent again. Every other refusal says the same
	// thing the next time.
	Fault bool
	// Busy is the server asking for the call later (429 Too Many Requests,
	// 408 Request Timeout): like a fault, it may be taken when sent again.
	Busy bool
}

// refusal is the factory's sentence refused at status, with its facts stamped.
func refusal(err error, status int) Refusal {
	return Refusal{error: err, Status: status,
		SignedOut: status == http.StatusUnauthorized,
		Forbidden: status == http.StatusForbidden,
		Missing:   status == http.StatusNotFound,
		Fault:     status >= http.StatusInternalServerError,
		Busy:      status == http.StatusTooManyRequests || status == http.StatusRequestTimeout}
}

func (r Refusal) Unwrap() error { return r.error }

// WorkerClient is one machine's worker door into a factory: attach once, then
// pull, heartbeat, report and done with the credential attach answered.
type WorkerClient struct {
	*Client
	credential string
	// RetryModel reads the current pin and whether retries can run.
	RetryModel func() (string, bool)
}

// Worker answers a worker door into the same factory as c. credential may be
// a cached one; an unknown one answers [ErrNotAttached] on first use.
func (c *Client) Worker(credential string) *WorkerClient {
	return &WorkerClient{Client: c, credential: credential}
}

// Base is the factory's origin this worker talks to.
func (w *WorkerClient) Base() string { return w.base }

// Credential is the bearer secret this worker holds now.
func (w *WorkerClient) Credential() string { return w.credential }

// Attach registers the machine and keeps the credential the factory answers.
// The access token, when the client has one, is what lets it in off loopback.
//
// The live-capacity attestation goes in [api.LiveCapacityHeader], never in the
// JSON: a factory that predates the field decodes strictly and would answer 422
// to the body, but ignores a header. It is one POST either way, never retried.
func (w *WorkerClient) Attach(ctx context.Context, body api.WorkerAttach) (api.WorkerAttached, error) {
	var out api.WorkerAttached
	extra := http.Header{}
	if body.BindSession {
		extra.Set(api.WorkerBindSessionHeader, "1")
	}
	if body.LiveCapacity {
		extra.Set(api.LiveCapacityHeader, api.LiveCapacityHeaderValue)
		body.LiveCapacity = false
	}
	// Cores goes in a header for the same reason: an older factory would
	// refuse it in the body.
	if body.Cores > 0 {
		extra.Set(api.WorkerCoresHeader, strconv.Itoa(body.Cores))
		body.Cores = 0
	}
	// The slot too: an older factory would refuse it in the body.
	if body.Slot > 0 {
		extra.Set(api.WorkerSlotHeader, strconv.Itoa(body.Slot))
		body.Slot = 0
	}
	_, err := w.sendWith(ctx, http.MethodPost, "/v1/workers/attach", w.token, extra, body, &out)
	if err == nil {
		w.credential = out.Credential
	}
	return out, err
}

// ErrSelfUnsupported is a factory that predates the capacity read. The worker
// keeps the capacity it has rather than guessing a new one.
var ErrSelfUnsupported = errors.New("factory worker: this factory does not report runner capacity")

// Self reads the capacity this runner's owner saved, with the worker's own
// credential. An older factory answers 404 or 405, which is
// [ErrSelfUnsupported]; an unknown credential is [ErrNotAttached].
func (w *WorkerClient) Self(ctx context.Context) (api.RunnerSelf, error) {
	var out api.RunnerSelf
	status, err := w.send(ctx, http.MethodGet, "/v1/runner/self", w.credential, nil, &out)
	if errors.Is(err, ErrLeaseGone) || status == http.StatusMethodNotAllowed {
		return api.RunnerSelf{}, ErrSelfUnsupported
	}
	return out, err
}

// Presence says whether this runner's computer is asleep.
func (w *WorkerClient) Presence(ctx context.Context, asleep bool) error {
	_, err := w.send(ctx, http.MethodPost, "/v1/runners/presence", w.credential, api.RunnerPresence{Asleep: asleep}, nil)
	return err
}

// Pull waits up to the factory's long-poll bound for a job. ok is false when
// none was offered.
func (w *WorkerClient) Pull(ctx context.Context) (api.WorkerPull, bool, error) {
	return w.pull(ctx, nil)
}

// PullQuotedRetry advertises support for the modern worker's model and budget guards.
func (w *WorkerClient) PullQuotedRetry(ctx context.Context) (api.WorkerPull, bool, error) {
	headers := http.Header{api.QuotedRetryHeader: {"1"}, api.WorkerModelQuoteHeader: {"1"}}
	if w.RetryModel != nil {
		if model, ok := w.RetryModel(); ok {
			headers.Set(api.RetryModelHeader, model)
		} else {
			headers.Del(api.QuotedRetryHeader)
		}
	}
	return w.pull(ctx, headers)
}

func (w *WorkerClient) pull(ctx context.Context, extra http.Header) (api.WorkerPull, bool, error) {
	var out api.WorkerPull
	status, err := w.sendWith(ctx, http.MethodGet, "/v1/workers/pull", w.credential, extra, nil, &out)
	return out, err == nil && status == http.StatusOK, err
}

// Heartbeat renews the lease and collects the verbs waiting for it.
func (w *WorkerClient) Heartbeat(ctx context.Context, lease string, acknowledged ...[]string) (api.WorkerHeartbeat, error) {
	var out api.WorkerHeartbeat
	var extra http.Header
	if len(acknowledged) > 0 {
		ids := acknowledged[0]
		if ids == nil {
			ids = []string{}
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return out, err
		}
		extra = http.Header{api.SignalAcksHeader: {string(raw)}}
	}
	_, err := w.sendWith(ctx, http.MethodPost, leasePath(lease, "heartbeat"), w.credential, extra, struct{}{}, &out)
	return out, err
}

// Report sends what the runner wrote since the last report.
func (w *WorkerClient) Report(ctx context.Context, lease string, report api.WorkerReport) error {
	request, err := PrepareWorkerReport(report, "")
	if err != nil {
		return err
	}
	return w.ReportPrepared(ctx, lease, request)
}

// PreparedWorkerReport freezes the complete request, including compatibility
// headers, so a lost reply cannot turn a retry into a different cost delta.
type PreparedWorkerReport struct {
	Body    json.RawMessage `json:"body"`
	Headers http.Header     `json:"headers"`
}

func PrepareWorkerReport(report api.WorkerReport, key string) (PreparedWorkerReport, error) {
	// Keep new model evidence out of the JSON older factories decode strictly.
	// Copy the steps: callers may reuse their report after this send.
	// Check names are read-side detail; older strict factories accept the original PR shape.
	if report.PR != nil {
		cp := *report.PR
		cp.CheckRuns = nil
		report.PR = &cp
	}
	if report.Merge != nil && report.Merge.PR != nil {
		merge := *report.Merge
		pr := *merge.PR
		pr.CheckRuns = nil
		merge.PR = &pr
		report.Merge = &merge
	}
	models := map[string]string{}
	chats := map[string]string{}
	runtime := map[string]api.StepRuntime{}
	// A reshaped pipeline also uses Step's read-side runtime fields. Runtime
	// travels only with named step reports; leave pipeline JSON legacy-safe.
	report.Pipeline = append([]api.Step(nil), report.Pipeline...)
	for i := range report.Pipeline {
		report.Pipeline[i].RoundLimit, report.Pipeline[i].Verification = 0, nil
		// A step's model pick is the person's, which the factory keeps itself
		// (run.applyPipeline); a factory older than picks refuses the field.
		report.Pipeline[i].UseModel = ""
	}
	report.Steps = append([]api.StepReport(nil), report.Steps...)
	for i := range report.Steps {
		if chat := report.Steps[i].Chat; chat != "" {
			chats[report.Steps[i].Name] = chat
			report.Steps[i].Chat = ""
		}
		if model := report.Steps[i].Model; model != "" {
			models[report.Steps[i].Name] = model
			report.Steps[i].Model = ""
		}
		var verificationFailureKey string
		if result := report.Steps[i].Result; result != nil && result.VerificationFailureKey != "" {
			copy := *result
			verificationFailureKey, copy.VerificationFailureKey = copy.VerificationFailureKey, ""
			report.Steps[i].Result = &copy
		}
		if report.Steps[i].RoundLimit > 0 || report.Steps[i].Verification != nil || verificationFailureKey != "" {
			runtime[report.Steps[i].Name] = api.StepRuntime{
				RoundLimit: report.Steps[i].RoundLimit, Verification: report.Steps[i].Verification,
				VerificationFailureKey: verificationFailureKey,
			}
		}
		report.Steps[i].RoundLimit, report.Steps[i].Verification = 0, nil
	}
	extra := http.Header{}
	if len(runtime) > 0 {
		raw, err := json.Marshal(runtime)
		if err != nil {
			return PreparedWorkerReport{}, err
		}
		if len(raw) > 64<<10 {
			return PreparedWorkerReport{}, errors.New("step runtime metadata exceeds 64 KiB")
		}
		extra.Set(api.StepRuntimeHeader, string(raw))
	}
	if len(chats) > 0 {
		raw, err := json.Marshal(chats)
		if err != nil {
			return PreparedWorkerReport{}, err
		}
		extra.Set(api.StepChatsHeader, string(raw))
	}
	if len(models) > 0 {
		raw, err := json.Marshal(models)
		if err != nil {
			return PreparedWorkerReport{}, err
		}
		extra.Set(api.StepModelsHeader, string(raw))
	}
	if len(report.Models) > 0 {
		raw, err := json.Marshal(report.Models)
		if err != nil {
			return PreparedWorkerReport{}, err
		}
		if len(raw) > 64<<10 {
			return PreparedWorkerReport{}, errors.New("model spend exceeds 64 KiB")
		}
		extra.Set(api.ModelSpendHeader, string(raw))
	}
	if key != "" {
		extra.Set("Idempotency-Key", key)
	}
	body, err := json.Marshal(report)
	return PreparedWorkerReport{Body: body, Headers: extra}, err
}

func (w *WorkerClient) ReportPrepared(ctx context.Context, lease string, request PreparedWorkerReport) error {
	_, err := w.sendWith(ctx, http.MethodPost, leasePath(lease, "report"), w.credential, request.Headers, request.Body, nil)
	return err
}

// Done names the job's final state and gives the lease back.
func (w *WorkerClient) Done(ctx context.Context, lease string, done api.WorkerDone) error {
	_, err := w.send(ctx, http.MethodPost, leasePath(lease, "done"), w.credential, done, nil)
	return err
}

// HandBack gives the lease back because this process is ending cleanly: the
// factory queues the job again at once, with no failure recorded. An older
// factory without the door answers an error, and the hold runs out as before.
func (w *WorkerClient) HandBack(ctx context.Context, lease string) error {
	_, err := w.send(ctx, http.MethodPost, leasePath(lease, "handback"), w.credential, struct{}{}, nil)
	return err
}

func leasePath(lease, verb string) string {
	return "/v1/workers/leases/" + url.PathEscape(lease) + "/" + verb
}

// send is one worker request with bearer as its credential. The statuses
// a worker acts on are errors of their own; any other refusal is the
// server's sentence.
func (w *WorkerClient) send(ctx context.Context, method, path, bearer string, in, out any) (int, error) {
	return w.sendWith(ctx, method, path, bearer, nil, in, out)
}

// sendWith is send plus fixed headers chosen by this package; no caller outside
// it can name one.
func (w *WorkerClient) sendWith(ctx context.Context, method, path, bearer string, extra http.Header, in, out any) (int, error) {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, w.base+path, body)
	if err != nil {
		return 0, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for name, values := range extra {
		req.Header[name] = values
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := w.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}
	switch {
	case resp.StatusCode == http.StatusNoContent:
		return resp.StatusCode, nil
	case resp.StatusCode == http.StatusUnauthorized && path != "/v1/workers/attach":
		return resp.StatusCode, ErrNotAttached
	case resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound:
		if resp.StatusCode == http.StatusConflict && sentence(raw).Error() == factory.WriteAccessRefusalWords {
			return resp.StatusCode, refusal(sentence(raw), resp.StatusCode)
		}
		if resp.Header.Get(api.LeaseWithdrawnHeader) == "1" {
			return resp.StatusCode, ErrLeaseWithdrawn
		}
		if resp.Header.Get(api.LeaseStoppedHeader) == "1" {
			return resp.StatusCode, ErrLeaseStopped
		}
		return resp.StatusCode, ErrLeaseGone
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return resp.StatusCode, refusal(sentence(raw), resp.StatusCode)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, json.Unmarshal(raw, out)
}

// PutClaimFile hands the factory one claim file's bytes for the lease's job,
// named by their sha256 ([factory.ClaimFile.ID]). It is sent before the report
// that names the file, which a factory keeps only with bytes it holds.
func (w *WorkerClient) PutClaimFile(ctx context.Context, lease, id string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, w.base+leasePath(lease, "claim-files/"+url.PathEscape(id)), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Accept", "application/json")
	if w.credential != "" {
		req.Header.Set("Authorization", "Bearer "+w.credential)
	}
	resp, err := w.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrNotAttached
	case resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound:
		if resp.Header.Get(api.LeaseWithdrawnHeader) == "1" {
			return ErrLeaseWithdrawn
		}
		if resp.Header.Get(api.LeaseStoppedHeader) == "1" {
			return ErrLeaseStopped
		}
		return ErrLeaseGone
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return refusal(sentence(raw), resp.StatusCode)
	}
	return nil
}

// Recover reconciles one retained report under the server's durable receipt.
// It is independent of a stale lease's report URL; the server checks ownership,
// current round and head before accepting any saved work or spending.
func (w *WorkerClient) Recover(ctx context.Context, id int, originalLease string, request PreparedWorkerReport, additionalCost float64) (api.WorkerRecovered, error) {
	var out api.WorkerRecovered
	_, err := w.send(ctx, http.MethodPost, fmt.Sprintf("/v1/workers/recover/%d", id), w.credential, api.WorkerRecovery{OriginalLease: originalLease, Body: request.Body, Headers: request.Headers, AdditionalCost: additionalCost}, &out)
	return out, err
}

// RecoveryRetry reads a typed user retry request without applying retained work.
func (w *WorkerClient) RecoveryRetry(ctx context.Context, id int) (time.Time, error) {
	var out api.WorkerRecovered
	_, err := w.send(ctx, http.MethodGet, fmt.Sprintf("/v1/workers/recover/%d", id), w.credential, nil, &out)
	return out.RetryRequestedAt, err
}

// StopAfterStep reads the person's current choice under this job's lease.
// A boundary reads it directly rather than waiting for a periodic heartbeat.
func (w *WorkerClient) StopAfterStep(ctx context.Context, lease string) (bool, error) {
	var out struct {
		On bool `json:"on"`
	}
	status, err := w.send(ctx, http.MethodGet, leasePath(lease, "stop-after-step"), w.credential, nil, &out)
	if status == http.StatusMethodNotAllowed || status == http.StatusNotFound && !errors.Is(err, ErrLeaseWithdrawn) {
		return false, nil
	}
	return out.On, err
}

// ErrPublishCheckUnavailable holds a write whose Stop check could not be answered.
// The worker retries the boundary while it still owns the lease.
var ErrPublishCheckUnavailable = errors.New("could not confirm Stop before publishing; work held, retrying")

// CheckPublish confirms publication is still authorized on the factory's current row.
func (w *WorkerClient) CheckPublish(ctx context.Context, lease string) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		// Bound each request without shortening the caller's retry window.
		requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var status int
		status, err = w.send(requestCtx, http.MethodGet, leasePath(lease, "publish-check"), w.credential, nil, nil)
		cancel()
		// Older factories have no endpoint and cannot confirm Stop at this boundary.
		if status == http.StatusNotFound && errors.Is(err, ErrLeaseGone) && !errors.Is(err, ErrLeaseWithdrawn) {
			return nil
		}
		if err == nil {
			return nil
		}
		// A 408 or a 429 is the factory busy, not a refusal: asked again it may
		// answer, so it holds the work like a 5xx.
		if status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests {
			return err
		}
		if attempt < 2 {
			select {
			case <-ctx.Done():
				return fmt.Errorf("%w: %w", ErrPublishCheckUnavailable, ctx.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return fmt.Errorf("%w: %w", ErrPublishCheckUnavailable, err)
}

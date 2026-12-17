package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"

	"github.com/Agent-Field/codeaf/internal/providerhttp"
)

const (
	maxMediaResponseBytes = 128 << 20
	maxVideoResponseBytes = 512 << 20

	defaultVideoPollInitial = 5 * time.Second
	defaultVideoPollMaximum = 20 * time.Second
	defaultVideoTimeout     = 10 * time.Minute
)

var ErrVideoTimeout = errors.New("video generation timed out")

// ErrMediaTooLarge is what a response over its byte ceiling is refused with.
// A body is NEVER cut at the ceiling and handed on: a truncated video or clip
// is a file that looks saved and does not play.
var ErrMediaTooLarge = errors.New("media response is over the size limit")

// readMediaBody reads one media response body whole, under a hard ceiling.
//
// THE CEILING IS CHECKED ONE BYTE PAST ITSELF. io.LimitReader(body, limit)
// alone cannot tell a body of exactly limit bytes from a longer one cut off at
// limit, so an oversize reply used to come back as a "successful" truncated
// artifact. Reading limit+1 and refusing on the extra byte is the whole fix,
// and a declared Content-Length over the limit is refused before a byte is
// read, so the usual oversize reply allocates nothing.
//
// An error status is read through the small error peek instead: its body is
// diagnosis text, truncating it is harmless, and a hostile 4xx must not be
// able to make the client buffer the ceiling. Every failure is reported to the
// call log here, so callers return the error as it comes.
func readMediaBody(response *http.Response, limit int64, what string) ([]byte, error) {
	payload, err := readBoundedMediaBody(response, limit, what)
	if err != nil {
		finishMediaResponse(response, response.StatusCode, err, nil)
		return nil, err
	}
	return payload, nil
}

func readBoundedMediaBody(response *http.Response, limit int64, what string) ([]byte, error) {
	failed := response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices
	if failed {
		limit = maxErrorPeek
	} else if response.ContentLength > limit {
		err := fmt.Errorf("%s is %d MB, over the %d MB limit: %w", what, response.ContentLength>>20, limit>>20, ErrMediaTooLarge)
		return nil, err
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return payload[:min(int64(len(payload)), limit)], fmt.Errorf("read %s: %w", what, err)
	}
	if int64(len(payload)) > limit {
		if failed {
			return payload[:limit], nil
		}
		err := fmt.Errorf("%s is over the %d MB limit and was discarded: %w", what, limit>>20, ErrMediaTooLarge)
		return payload[:limit], err
	}
	return payload, nil
}

// ImageRequest is OpenRouter's non-streaming image generation request.
//
// InputReferences carries the SAME envelope the video endpoint takes and not a
// bare URL, because that is what /api/v1/images validates against: a plain
// string comes back as `{"expected":"object","path":["input_references",0]}`
// with the whole render refused. One reference type for both endpoints, so the
// shape cannot drift out of step in one of them again.
type ImageRequest struct {
	ChatLimit       ChatImageLimit   `json:"-"`
	Provider        *providerPrefs   `json:"provider,omitempty"`
	Model           string           `json:"model"`
	Prompt          string           `json:"prompt"`
	N               int              `json:"n,omitempty"`
	Size            string           `json:"size,omitempty"`
	Resolution      string           `json:"resolution,omitempty"`
	AspectRatio     string           `json:"aspect_ratio,omitempty"`
	OutputFormat    string           `json:"output_format,omitempty"`
	InputReferences []ImageReference `json:"input_references,omitempty"`
}

// PinMaker sends an image only to the endpoint whose terms were quoted.
func (r *ImageRequest) PinMaker(endpoint string) {
	no, yes := false, true
	r.Provider = &providerPrefs{Only: []string{endpoint}, AllowFallbacks: &no, RequireParameters: &yes}
}

type GeneratedImage struct {
	Base64    string `json:"b64_json"`
	MediaType string `json:"media_type"`
}

// ImageExtension names an image from its bytes, using the provider's declared
// type only when the bytes do not identify a supported format. The saved suffix
// must describe what a file contains even when a provider mislabels its reply.
func ImageExtension(data []byte, declared string) string {
	if extension, ok := imageExtensionForType(http.DetectContentType(data)); ok {
		return extension
	}
	if extension, ok := imageExtensionForType(declared); ok {
		return extension
	}
	return ".png"
}

func imageExtensionForType(mediaType string) (string, bool) {
	mediaType = strings.ToLower(strings.TrimSpace(strings.Split(mediaType, ";")[0]))
	switch mediaType {
	case "image/png":
		return ".png", true
	case "image/jpeg", "image/jpg":
		return ".jpg", true
	case "image/webp":
		return ".webp", true
	case "image/gif":
		return ".gif", true
	default:
		return "", false
	}
}

type ImageResponse struct {
	Data  []GeneratedImage `json:"data"`
	Usage *ai.Usage        `json:"usage,omitempty"`
}

func (r *ImageResponse) keepMediaUsage(usage *ai.Usage) { r.Usage = usage }

type SpeechRequest struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	Voice          string `json:"voice,omitempty"`
	ResponseFormat string `json:"response_format"`
}

type SpeechResponse struct {
	Audio []byte
	Usage *ai.Usage
}

// ImageReference is the OpenRouter image-ref envelope, and it is ONE envelope
// for every endpoint that takes a picture as input: the image endpoint's
// input_references, and the video endpoint's first / last frames and style
// references. FrameType is a video-only slot and is omitted everywhere else.
type ImageReference struct {
	Type      string            `json:"type"`
	ImageURL  ImageReferenceURL `json:"image_url"`
	FrameType string            `json:"frame_type,omitempty"`
}

type ImageReferenceURL struct {
	URL string `json:"url"`
}

type VideoRequest struct {
	Model           string           `json:"model"`
	Prompt          string           `json:"prompt"`
	Duration        int              `json:"duration,omitempty"`
	Resolution      string           `json:"resolution,omitempty"`
	AspectRatio     string           `json:"aspect_ratio,omitempty"`
	FrameImages     []ImageReference `json:"frame_images,omitempty"`
	InputReferences []ImageReference `json:"input_references,omitempty"`
	GenerateAudio   *bool            `json:"generate_audio,omitempty"`
	Seed            *int             `json:"seed,omitempty"`
}

// NewImageReference is the one place the envelope is built, so no caller has to
// remember that the type word is "image_url" and that the URL lives one level
// down. Every reference on every endpoint goes through here.
func NewImageReference(url string) ImageReference {
	return ImageReference{Type: "image_url", ImageURL: ImageReferenceURL{URL: url}}
}

type VideoResponse struct {
	Video []byte
	Usage *ai.Usage
}

type videoJob struct {
	ID           string          `json:"id"`
	PollingURL   string          `json:"polling_url"`
	Status       string          `json:"status"`
	UnsignedURLs []string        `json:"unsigned_urls"`
	Usage        *ai.Usage       `json:"usage,omitempty"`
	Error        json.RawMessage `json:"error,omitempty"`
}

// MediaClient owns the non-chat OpenRouter endpoints while sharing the
// adapter's bearer key, attribution headers, timeout, and in-memory test seam.
type MediaClient struct {
	config Config
	http   *http.Client
	// The media adapter uses the same pre-send connection recovery primitive.
	// Accepted jobs and partial response bodies are never resubmitted here.
	connection *Client

	// Video generation is synchronous to callers but asynchronous on the wire.
	// These seams keep the production backoff honest while tests advance a fake
	// clock and never perform a real sleep.
	videoNow         func() time.Time
	videoWait        func(context.Context, time.Duration) error
	videoPollInitial time.Duration
	videoPollMaximum time.Duration
	videoTimeout     time.Duration
}

func NewMediaClient(config Config) (*MediaClient, error) {
	if strings.TrimSpace(config.APIKey) == "" {
		return nil, fmt.Errorf("provider API key is required")
	}
	if strings.TrimSpace(config.BaseURL) == "" {
		return nil, fmt.Errorf("provider base URL is required")
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Transport: SharedTransport(), Timeout: config.Timeout, CheckRedirect: providerhttp.CheckRedirect}
	}
	client = providerhttp.Clone(client)
	return &MediaClient{
		config: config, http: client, videoNow: time.Now, videoWait: waitContext,
		connection:       &Client{http: client, wait: waitContext},
		videoPollInitial: defaultVideoPollInitial, videoPollMaximum: defaultVideoPollMaximum,
		videoTimeout: defaultVideoTimeout,
	}, nil
}

// ImageQuote binds one request to the endpoint and billable image count that
// were priced at approval. The Images API does not accept a dollar cap.
type ImageQuote struct {
	Budget                  *QuoteBudget
	Endpoint, Size, Aspect  string
	OutputCount, InputCount int
	used                    bool
}

type imageQuoteContextKey struct{}

func WithImageQuote(ctx context.Context, quote *ImageQuote) context.Context {
	return context.WithValue(ctx, imageQuoteContextKey{}, quote)
}

func (c *MediaClient) GenerateImage(ctx context.Context, request ImageRequest) (*ImageResponse, error) {
	if ctx.Value(quoteBudgetContextKey{}) != nil {
		return nil, ErrQuoteUnsupported
	}
	if quote, ok := ctx.Value(imageQuoteContextKey{}).(*ImageQuote); ok {
		size := request.Size
		if request.Resolution != "" {
			size = request.Resolution
		}
		budget := quote.Budget
		if c.config.Direct || c.config.BaseURL != "https://openrouter.ai/api/v1" ||
			budget == nil || budget.ID == "" || budget.Model != request.Model ||
			!finiteNonnegative(budget.USD*(1+QuoteOverrunMargin)) || quote.Endpoint == "" ||
			request.N <= 0 || request.N != quote.OutputCount || len(request.InputReferences) != quote.InputCount ||
			!strings.EqualFold(quote.Size, size) || quote.Aspect != request.AspectRatio {
			return nil, ErrQuoteUnsupported
		}
		if request.ChatLimit.MaxTokens != 0 &&
			(request.ChatLimit.Provider != quote.Endpoint || request.ChatLimit.USD != budget.USD) {
			return nil, ErrQuoteUnsupported
		}
		budget.mu.Lock()
		defer budget.mu.Unlock()
		if budget.held != nil {
			return nil, budget.held
		}
		if quote.used {
			return nil, ErrQuoteUnsupported
		}
		quote.used = true
		no := false
		request.Provider = &providerPrefs{Only: []string{quote.Endpoint}, AllowFallbacks: &no}
		generate := c.generateImage
		if request.ChatLimit.MaxTokens != 0 {
			generate = c.generateBoundedChatImage
		}
		reply, err := generate(ctx, request)
		var usage *ai.Usage
		if reply != nil {
			usage = reply.Usage
		}
		return reply, budget.settle(ctx, request.Model, usage, err)
	}
	if request.ChatLimit.MaxTokens != 0 {
		return nil, ErrQuoteUnsupported
	}
	return c.generateImage(ctx, request)
}

func (c *MediaClient) generateImage(ctx context.Context, request ImageRequest) (*ImageResponse, error) {
	if request.Provider == nil && strings.TrimSpace(request.OutputFormat) == "" {
		request.OutputFormat = "png"
	}
	var response ImageResponse
	headers, err := c.postJSON(ctx, "/images", request, &response, request.Model)
	response.Usage = mediaUsageWithHeaders(response.Usage, headers)
	if err != nil && response.Usage == nil {
		return nil, err
	}
	return &response, err
}

func (c *MediaClient) Speak(ctx context.Context, request SpeechRequest) (*SpeechResponse, error) {
	if strings.TrimSpace(request.ResponseFormat) == "" {
		request.ResponseFormat = "mp3"
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("marshal speech request: %w", err)
	}
	response, err := c.do(ctx, "/audio/speech", body, request.Model)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	payload, err := readMediaBody(response, maxMediaResponseBytes, "speech response")
	if err != nil {
		return nil, err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		err := apiError(response.StatusCode, payload)
		finishMediaResponse(response, response.StatusCode, err, nil)
		return nil, err
	}
	usage := usageFromHeaders(response.Header)
	finishMediaResponse(response, response.StatusCode, nil, usage)
	return &SpeechResponse{Audio: payload, Usage: usage}, nil
}

// GenerateVideo submits one asynchronous OpenRouter job, waits through its
// pending/in-progress states, and downloads the first completed artifact. The
// method is deliberately synchronous: a leaf tool does not return a path until
// that path names a complete local video.
func (c *MediaClient) GenerateVideo(ctx context.Context, request VideoRequest) (*VideoResponse, error) {
	videoCtx, cancel := context.WithTimeout(ctx, c.videoTimeout)
	defer cancel()
	response, err := c.generateVideo(videoCtx, request)
	if errors.Is(videoCtx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w after %s", ErrVideoTimeout, c.videoTimeout)
	}
	return response, err
}

func (c *MediaClient) generateVideo(ctx context.Context, request VideoRequest) (*VideoResponse, error) {
	var job videoJob
	if _, err := c.postJSON(ctx, "/videos", request, &job, request.Model); err != nil {
		return nil, err
	}
	if strings.TrimSpace(job.ID) == "" {
		return nil, fmt.Errorf("video submission returned no job id")
	}
	if strings.EqualFold(strings.TrimSpace(job.Status), "completed") {
		return c.downloadVideo(ctx, job, request.Model)
	}

	pollingURL := strings.TrimSpace(job.PollingURL)
	if pollingURL == "" {
		pollingURL = c.mediaEndpoint("/videos/" + url.PathEscape(job.ID))
	} else {
		var err error
		pollingURL, err = c.resolveEndpoint(pollingURL)
		if err != nil {
			return nil, fmt.Errorf("resolve video polling URL: %w", err)
		}
	}

	started := c.videoNow()
	deadline := started.Add(c.videoTimeout)
	delay := c.videoPollInitial
	for {
		now := c.videoNow()
		if !now.Before(deadline) {
			return nil, fmt.Errorf("%w after %s", ErrVideoTimeout, c.videoTimeout)
		}
		if remaining := deadline.Sub(now); delay > remaining {
			delay = remaining
		}
		if err := c.videoWait(ctx, delay); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return nil, fmt.Errorf("%w after %s", ErrVideoTimeout, c.videoTimeout)
			}
			return nil, fmt.Errorf("wait for video job: %w", err)
		}
		if !c.videoNow().Before(deadline) {
			return nil, fmt.Errorf("%w after %s", ErrVideoTimeout, c.videoTimeout)
		}

		if err := c.getJSON(ctx, pollingURL, &job, request.Model); err != nil {
			return nil, fmt.Errorf("video polling at %s failed: %w", pollingHost(pollingURL), err)
		}
		switch strings.ToLower(strings.TrimSpace(job.Status)) {
		case "pending", "in_progress":
			if delay < c.videoPollMaximum {
				delay *= 2
				if delay > c.videoPollMaximum {
					delay = c.videoPollMaximum
				}
			}
		case "completed":
			return c.downloadVideo(ctx, job, request.Model)
		case "failed", "cancelled", "expired":
			return nil, fmt.Errorf("video job %s: %s", job.Status, videoErrorDetail(job.Error))
		default:
			return nil, fmt.Errorf("video job returned unknown status %q", job.Status)
		}
	}
}

func (c *MediaClient) downloadVideo(ctx context.Context, job videoJob, model string) (*VideoResponse, error) {
	if len(job.UnsignedURLs) == 0 || strings.TrimSpace(job.UnsignedURLs[0]) == "" {
		return nil, fmt.Errorf("completed video job returned no download URL")
	}
	endpoint, err := c.resolveEndpoint(job.UnsignedURLs[0])
	if err != nil {
		return nil, fmt.Errorf("resolve video download URL: %w", err)
	}
	// THE CREDENTIAL IS SCOPED TO THE HOST, not withheld from every host.
	//
	// The field is called unsigned_urls, and the first reading of that was "this
	// is object storage, never forward the bearer". It is half right: OpenRouter
	// answers a completed job with a SAME-ORIGIN content URL —
	// <base>/videos/<id>/content?index=0 — and that endpoint requires the bearer
	// like every other endpoint on the host. Withholding it there returned
	// 401 `No cookie auth credentials found`, which flowed into apiError and
	// landed a successful, already-paid render on the model's belt as a failure.
	//
	// So the rule is the narrow one the original comment was reaching for: send
	// the key iff the download host is the host we were configured to talk to,
	// and withhold it anywhere else. Genuinely off-site storage still never sees
	// it, and the router's own content endpoint works.
	response, err := c.doEndpoint(ctx, http.MethodGet, endpoint, nil, c.sameHostAsBase(endpoint), model)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	payload, err := readMediaBody(response, maxVideoResponseBytes, "video response")
	if err != nil {
		return nil, err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		err := apiError(response.StatusCode, payload)
		finishMediaResponse(response, response.StatusCode, err, nil)
		return nil, err
	}
	if len(payload) == 0 {
		err := fmt.Errorf("video download was empty")
		finishMediaResponse(response, response.StatusCode, err, nil)
		return nil, err
	}
	finishMediaResponse(response, response.StatusCode, nil, nil)
	return &VideoResponse{Video: payload, Usage: job.Usage}, nil
}

func (c *MediaClient) postJSON(ctx context.Context, path string, request any, target any, model string) (http.Header, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("marshal media request: %w", err)
	}
	response, err := c.do(ctx, path, body, model)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	image, _ := target.(interface{ keepMediaUsage(*ai.Usage) })
	if ctx.Value(imageQuoteContextKey{}) == nil {
		image = nil
	}
	payload, err := readBoundedMediaBody(response, maxMediaResponseBytes, "media response")
	var envelope struct {
		Usage *ai.Usage `json:"usage"`
	}
	if err == nil && (response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices) {
		err = apiError(response.StatusCode, payload)
	}
	if err != nil {
		var usage *ai.Usage
		if image != nil {
			_ = json.Unmarshal(payload, &envelope)
			usage = mediaUsageWithHeaders(envelope.Usage, response.Header)
			if path == boundedChatImagePath && !confirmedQuotedUsage(usage) {
				usage = readChatImageUsage(payload)
			}
			image.keepMediaUsage(usage)
		}
		finishMediaResponse(response, response.StatusCode, err, usage)
		return nil, err
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		var usage *ai.Usage
		if image != nil {
			usage = mediaUsageWithHeaders(envelope.Usage, response.Header)
			if path == boundedChatImagePath && !confirmedQuotedUsage(usage) {
				usage = readChatImageUsage(payload)
			}
			image.keepMediaUsage(usage)
		}
		finishMediaResponse(response, response.StatusCode, err, usage)
		return nil, fmt.Errorf("decode media response: %w", err)
	}
	envelope.Usage = mediaUsageWithHeaders(envelope.Usage, response.Header)
	if err := json.Unmarshal(payload, target); err != nil {
		if image != nil {
			image.keepMediaUsage(envelope.Usage)
		}
		finishMediaResponse(response, response.StatusCode, err, envelope.Usage)
		return nil, fmt.Errorf("decode media response: %w", err)
	}
	finishMediaResponse(response, response.StatusCode, nil, envelope.Usage)
	return response.Header.Clone(), nil
}

func (c *MediaClient) getJSON(ctx context.Context, endpoint string, target any, model string) error {
	response, err := c.doEndpoint(ctx, http.MethodGet, endpoint, nil, c.sameHostAsBase(endpoint), model)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	payload, err := readMediaBody(response, maxMediaResponseBytes, "media response")
	if err != nil {
		return err
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		err := apiError(response.StatusCode, payload)
		finishMediaResponse(response, response.StatusCode, err, nil)
		return err
	}
	var envelope struct {
		Usage *ai.Usage `json:"usage"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		finishMediaResponse(response, response.StatusCode, err, nil)
		return fmt.Errorf("decode media response: %w", err)
	}
	envelope.Usage = mediaUsageWithHeaders(envelope.Usage, response.Header)
	if err := json.Unmarshal(payload, target); err != nil {
		finishMediaResponse(response, response.StatusCode, err, envelope.Usage)
		return fmt.Errorf("decode media response: %w", err)
	}
	if job, ok := target.(*videoJob); ok {
		job.Usage = mediaUsageWithHeaders(job.Usage, response.Header)
	}
	// The completed poll is the billed job. Its artifact download records its
	// own request without charging that same job a second time.
	finishMediaResponse(response, response.StatusCode, nil, envelope.Usage)
	return nil
}

func (c *MediaClient) do(ctx context.Context, path string, body []byte, model string) (*http.Response, error) {
	if c.config.deniesDataCollection(c.config.BaseURL) {
		if hasGoogleData(ctx) {
			body = rewriteDataPolicy(body, true, true)
		} else {
			body = ensureDataCollectionDeny(body)
		}
	}
	return c.doEndpoint(ctx, http.MethodPost, c.mediaEndpoint(path), body, true, model)
}

// quotedMediaTransport makes redirects terminal before net/http can parse
// Location or discard a rejected response that carries a charge.
type quotedMediaTransport struct{ http.RoundTripper }

func (t quotedMediaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.RoundTripper.RoundTrip(req)
	if err == nil && response != nil && response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
		terminal := *response
		terminal.Header = response.Header.Clone()
		terminal.Header.Del("Location")
		return &terminal, nil
	}
	return response, err
}

// doEndpoint sends one media request and, on a failure that came BEFORE the
// request left, waits for the origin rather than giving up on it.
//
// THE MODEL TRAVELS WITH THE REQUEST, and it is a parameter rather than a field
// because this one client serves five verbs and every call names its own model.
// It is what the wait is announced against: a phase for a model nobody named
// belongs to nobody, and internal/tui3's PostPhaseNews drops it — which is how
// a picture whose connection had gone drew nothing at all while it waited.
func (c *MediaClient) doEndpoint(ctx context.Context, method, endpoint string, body []byte, authenticated bool, model string) (*http.Response, error) {
	// Every media adapter shares this door, including music and transcription.
	if err := refuseObserved(ctx, SurfaceMedia); err != nil {
		return nil, err
	}
	ctx = beginMediaCall(ctx, model)
	var recovery connectionRetry
	defer recovery.release()
	for {
		if c.connection != nil && authenticated {
			if _, err := c.connection.waitConnection(ctx, model, endpoint, false); err != nil {
				finishMediaCall(ctx, 0, err, nil)
				return nil, err
			}
		}
		var sent atomic.Bool
		requestCtx := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
			WroteRequest: func(httptrace.WroteRequestInfo) { sent.Store(true) },
		})
		request, err := http.NewRequestWithContext(requestCtx, method, endpoint, bytes.NewReader(body))
		if err != nil {
			finishMediaCall(ctx, 0, err, nil)
			return nil, fmt.Errorf("create media request: %w", err)
		}
		if len(body) > 0 {
			request.Header.Set("Content-Type", "application/json")
		}
		if authenticated {
			request.Header.Set("Authorization", "Bearer "+c.config.APIKey)
			// Unconditional rather than gated on the router hint: every endpoint this
			// client speaks to is a router media endpoint, and an attribution header
			// is inert anywhere it is not read.
			ApplyAttribution(request.Header)
		}
		client := c.http
		quoted := ctx.Value(imageQuoteContextKey{}) != nil
		if quoted {
			fixed := *client
			if fixed.Transport == nil {
				fixed.Transport = http.DefaultTransport
			}
			fixed.Transport = quotedMediaTransport{fixed.Transport}
			client = &fixed
			request.GetBody = nil
		}
		response, err := providerhttp.Do(client, request)
		if err != nil {
			if !quoted && authenticated && c.connection != nil && connectionFailure(err) && !sent.Load() && ctx.Err() == nil {
				if err := c.connection.recoverBeforeSend(ctx, &recovery, model, endpoint); err != nil {
					finishMediaCall(ctx, 0, err, nil)
					return nil, err
				}
				continue
			}
			err := fmt.Errorf("execute media request: %w", err)
			finishMediaCall(ctx, 0, err, nil)
			return nil, err
		}
		if response.Request == nil {
			response.Request = request
		}
		return response, nil
	}
}

func (c *MediaClient) mediaEndpoint(path string) string {
	return strings.TrimSuffix(strings.TrimSpace(c.config.BaseURL), "/") + path
}

// sameHostAsBase scopes polling and download credentials to the configured
// origin: scheme, case-insensitive hostname and effective port. Unreadable URLs
// and URLs carrying their own userinfo never receive the provider bearer.
func (c *MediaClient) sameHostAsBase(endpoint string) bool {
	target, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return false
	}
	base, err := url.Parse(strings.TrimSpace(c.config.BaseURL))
	if err != nil {
		return false
	}
	return providerhttp.SameOrigin(target, base) && target.User == nil
}

func (c *MediaClient) resolveEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	reference, err := url.Parse(raw)
	if err != nil {
		return "", invalidMediaEndpoint(raw)
	}
	if _, err := url.QueryUnescape(reference.RawQuery); err != nil {
		return "", invalidMediaEndpoint(raw)
	}
	if reference.IsAbs() {
		return reference.String(), nil
	}
	base, err := url.Parse(strings.TrimSuffix(strings.TrimSpace(c.config.BaseURL), "/") + "/")
	if err != nil {
		return "", invalidMediaEndpoint(c.config.BaseURL)
	}
	if strings.HasPrefix(raw, "/") {
		base.Path = "/"
	}
	return base.ResolveReference(reference).String(), nil
}

func waitContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func videoErrorDetail(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "the provider did not include an error detail"
	}
	var message string
	if json.Unmarshal(raw, &message) == nil && strings.TrimSpace(message) != "" {
		return strings.Join(strings.Fields(message), " ")
	}
	var object struct {
		Message string `json:"message"`
		Detail  string `json:"detail"`
		Code    string `json:"code"`
	}
	if json.Unmarshal(raw, &object) == nil {
		detail := strings.TrimSpace(object.Message)
		if detail == "" {
			detail = strings.TrimSpace(object.Detail)
		}
		if detail != "" && object.Code != "" {
			detail = object.Code + ": " + detail
		}
		if detail != "" {
			return strings.Join(strings.Fields(detail), " ")
		}
	}
	return strings.Join(strings.Fields(string(raw)), " ")
}

// OpenRouter's image response carries usage in JSON. Its raw speech response
// has no body slot for usage, so accept the cost header when the deployment
// supplies one; Calls is still accounted by the executor on every success.
// mediaUsageWithHeaders preserves the body's token counts when only its cost
// comes through a header. An explicit body cost remains the authority, so two
// ways of reporting one price cannot replace or charge it twice.
func mediaUsageWithHeaders(usage *ai.Usage, headers http.Header) *ai.Usage {
	if confirmedQuotedUsage(usage) {
		return usage
	}
	header := usageFromHeaders(headers)
	if usage == nil {
		return header
	}
	usage.Cost = nil
	if header != nil {
		usage.Cost = header.Cost
	}
	return usage
}

func usageFromHeaders(headers http.Header) *ai.Usage {
	for _, name := range []string{"X-OpenRouter-Cost", "OpenRouter-Cost"} {
		raw := strings.TrimSpace(headers.Get(name))
		if raw == "" {
			continue
		}
		cost, err := strconv.ParseFloat(raw, 64)
		if err == nil && finiteNonnegative(cost) {
			return &ai.Usage{Cost: &cost}
		}
	}
	return nil
}

func pollingHost(endpoint string) string { u, _ := url.Parse(endpoint); return providerhttp.Host(u) }

// Even an invalid signed URL may contain credentials in its query or path.
// Parse only its authority for diagnostics; never wrap net/url's raw error.
func invalidMediaEndpoint(raw string) error {
	host := "unknown host"
	_, authority, absolute := strings.Cut(raw, "://")
	if !absolute && strings.HasPrefix(raw, "//") {
		authority, absolute = strings.TrimPrefix(raw, "//"), true
	}
	if absolute {
		if end := strings.IndexAny(authority, "/?#"); end >= 0 {
			authority = authority[:end]
		}
		if endpoint, err := url.Parse("//" + authority); err == nil {
			host = providerhttp.Host(endpoint)
		}
	}
	return fmt.Errorf("invalid media URL at %s; check the provider's job address", host)
}

package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
	lanes "github.com/Agent-Field/codeaf/internal/lane"
)

const policyTestRouter = "https://openrouter.ai/api/v1"
const policyTestModel = "fixture/privacy"
const policyTestAnswer = `{"model":"fixture/privacy","provider":"Alpha","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`
const policyTestStream = `data: {"model":"fixture/privacy","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"

func forEachDataPolicyBase(t *testing.T, run func(*testing.T, Config, bool)) {
	t.Helper()
	for _, test := range []struct {
		name, base   string
		direct, deny bool
	}{
		{name: "OpenRouter", base: policyTestRouter, deny: true},
		{name: "loopback"},
		{name: "external", base: "https://example.invalid/v1"},
		{name: "direct", base: policyTestRouter, direct: true},
		{name: "domain in path", base: "https://proxy.invalid/openrouter.ai/v1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			forgetLanes(t)
			run(t, Config{APIKey: "fixture", BaseURL: test.base, Direct: test.direct,
				Model: policyTestModel, Routing: StaticRouting(RoutingSimple)}, test.deny)
		})
	}
}

// onlyDataPolicy is what a request nobody routed carries on an OpenRouter base:
// no routing preference of any kind, and the data policy alone.
func onlyDataPolicy(prefs map[string]any) bool {
	return len(prefs) == 1 && prefs["data_collection"] == dataCollectionDeny
}

func dataPolicyTransport(t *testing.T, cfg Config, handler http.Handler) Config {
	t.Helper()
	if cfg.BaseURL == "" {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		cfg.BaseURL, cfg.HTTPClient = server.URL+"/v1", server.Client()
	} else {
		cfg.HTTPClient = handlerClient(handler)
	}
	return cfg
}

func checkDataPolicyBody(t *testing.T, body []byte, deny bool, want map[string]string) {
	t.Helper()
	var request map[string]json.RawMessage
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatalf("invalid request JSON: %v", err)
	}
	var provider map[string]json.RawMessage
	if raw := request["provider"]; raw != nil {
		if err := json.Unmarshal(raw, &provider); err != nil {
			t.Fatalf("invalid provider object: %v", err)
		}
	}
	if !deny {
		if strings.Contains(string(body), `"data_collection"`) {
			t.Fatalf("request to a non-router or direct base carried the policy: %s", body)
		}
		return
	}
	got := make(map[string]string, len(provider))
	for key, value := range provider {
		got[key] = string(value)
	}
	expected := map[string]string{"data_collection": `"deny"`}
	maps.Copy(expected, want)
	if !maps.Equal(got, expected) {
		t.Fatalf("provider = %s, want %v", request["provider"], expected)
	}
}

func TestDataPolicyOnChatWire(t *testing.T) {
	forEachDataPolicyBase(t, func(t *testing.T, cfg Config, deny bool) {
		for _, test := range []struct {
			name string
			want map[string]string
			call func(*testing.T, *Client) error
		}{
			{name: "simple", call: func(t *testing.T, c *Client) error {
				_, err := c.CompleteWithMessages(t.Context(), userMessages("hello"))
				return err
			}},
			{name: "ordered", want: map[string]string{"order": `["Alpha","Beta"]`, "allow_fallbacks": "true"}, call: func(t *testing.T, c *Client) error {
				ctx := WithProviderOrder(t.Context(), []string{"Alpha", "Beta"}, true)
				_, err := c.CompleteWithMessages(ctx, userMessages("hello"))
				return err
			}},
			{name: "pinned", want: map[string]string{"only": `["Alpha"]`, "allow_fallbacks": "false"}, call: func(t *testing.T, c *Client) error {
				pinned(t, LanePin{Lane: "Alpha"})
				_, err := c.CompleteWithMessages(WithRole(t.Context(), lanes.RoleTalk), userMessages("hello"))
				return err
			}},
			{name: "rescue arm", want: map[string]string{"only": `["Beta"]`, "allow_fallbacks": "false"}, call: func(t *testing.T, c *Client) error {
				// The race enters the streaming path with the replacement lane on this context.
				ctx := withHedgeLane(t.Context(), "Beta")
				_, _, err := c.completeWithMessagesStreaming(ctx, nil, userMessages("hello"))
				return err
			}},
			{name: "document", call: func(t *testing.T, c *Client) error {
				_, err := c.ParseDocument(t.Context(), DocumentRequest{Filename: "file.pdf", MediaType: "application/pdf", Data: []byte("fixture"), Engine: DocumentParseNative})
				return err
			}},
			{name: "probe", want: map[string]string{"only": `["Alpha"]`, "allow_fallbacks": "false"}, call: func(t *testing.T, c *Client) error {
				_, err := c.probeLane(t.Context(), policyTestModel, "Alpha")
				return err
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				recorded := &capture{}
				config := dataPolicyTransport(t, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					recorded.record(r)
					if test.name == "probe" {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = io.WriteString(w, policyTestStream)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, policyTestAnswer)
				}))
				client, err := NewClient(config)
				if err != nil {
					t.Fatal(err)
				}
				if err := test.call(t, client); err != nil {
					t.Fatal(err)
				}
				if n := recorded.count(); n != 1 {
					t.Fatalf("sent %d requests, want one", n)
				}
				checkDataPolicyBody(t, recorded.raw[0], deny, test.want)
			})
		}

		t.Run("retry encodes", func(t *testing.T) {
			if cfg.BaseURL == "" {
				cfg = dataPolicyTransport(t, cfg, http.NotFoundHandler())
			}
			client, err := NewClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			pinned(t, LanePin{Lane: "Alpha"})
			request := &ai.Request{Model: policyTestModel, Messages: userMessages("hello")}
			choice := &lanes.Choice{Only: []string{"Alpha"}, Pinned: true}
			for _, knobs := range []callKnobs{
				{laneChoice: choice, relaxed: relaxEndpointFilter},
				{laneChoice: choice, noProvider: true},
			} {
				body, err := client.encodeRequest(request, knobs)
				if err != nil {
					t.Fatal(err)
				}
				checkDataPolicyBody(t, body, deny, nil)
				if client.prefSent.Load() {
					t.Fatal("a retry without routing preferences counted as sending them")
				}
			}
		})

		t.Run("tool loop", func(t *testing.T) {
			recorded := &capture{}
			config := dataPolicyTransport(t, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				recorded.record(r)
				w.Header().Set("Content-Type", "application/json")
				if recorded.count() == 1 {
					_, _ = io.WriteString(w, `{"model":"fixture/privacy","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"call-1","type":"function","function":{"name":"read","arguments":"{}"}}]}}]}`)
					return
				}
				_, _ = io.WriteString(w, policyTestAnswer)
			}))
			client, err := NewClient(config)
			if err != nil {
				t.Fatal(err)
			}
			tools := []ai.ToolDefinition{{Type: "function", Function: ai.ToolFunction{Name: "read"}}}
			dispatch := func(context.Context, string, map[string]any) (map[string]any, error) {
				return map[string]any{"text": "tool output"}, nil
			}
			_, trace, err := client.ExecuteToolCallLoop(t.Context(), userMessages("read a file"), tools,
				ai.ToolCallConfig{MaxTurns: 2, MaxToolCalls: 2}, dispatch)
			if err != nil || trace.TotalToolCalls != 1 || recorded.count() != 2 || !strings.Contains(string(recorded.raw[1]), `"role":"tool"`) {
				t.Fatalf("tool loop did not return its result to the model: trace=%+v, err=%v", trace, err)
			}
			for _, raw := range recorded.raw {
				checkDataPolicyBody(t, raw, deny, nil)
			}
		})
	})
}

func TestDataPolicyFollowsTheOverflowDestination(t *testing.T) {
	for _, test := range []struct {
		name, from, to string
		want           bool
	}{
		{"onto OpenRouter", "https://example.invalid/v1", policyTestRouter, true},
		{"off OpenRouter", policyTestRouter, "https://example.invalid/v1", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorded := &capture{}
			client, err := NewClient(Config{APIKey: "fixture", BaseURL: test.from, PlanOverflow: test.to,
				OverflowOnPlanPause: true, Model: policyTestModel, Routing: StaticRouting(RoutingSimple),
				HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					recorded.record(r)
					w.Header().Set("Content-Type", "application/json")
					if strings.HasPrefix(r.URL.String(), test.from+"/") {
						w.WriteHeader(http.StatusTooManyRequests)
						_, _ = io.WriteString(w, `{"error":{"code":"1316","message":"Insufficient balance for extra usage"}}`)
						return
					}
					_, _ = io.WriteString(w, policyTestAnswer)
				})),
			})
			if err != nil {
				t.Fatal(err)
			}
			tools := []ai.ToolDefinition{{Type: "function", Function: ai.ToolFunction{
				Name: "query", Parameters: map[string]any{"type": "object", "example": map[string]any{"data_collection": "deny"}},
			}}}
			if _, err := client.CompleteWithMessages(t.Context(), userMessages("hello"), ai.WithTools(tools)); err != nil {
				t.Fatal(err)
			}
			if n := recorded.count(); n != 2 {
				t.Fatalf("sent %d requests, want the plan request and the overflow", n)
			}
			for index, deny := range []bool{!test.want, test.want} {
				// Keep the schema literal out of the provider check, and make sure it survived.
				const example = `"example":{"data_collection":"deny"}`
				raw := string(recorded.raw[index])
				if !strings.Contains(raw, example) {
					t.Fatalf("request lost its tool schema: %s", raw)
				}
				checkDataPolicyBody(t, []byte(strings.Replace(raw, example, `"example":{}`, 1)), deny, nil)
			}
		})
	}
}

func TestDataPolicyOnMediaWire(t *testing.T) {
	forEachDataPolicyBase(t, func(t *testing.T, cfg Config, deny bool) {
		for _, test := range []struct {
			name, path, contentType, reply string
			want                           map[string]string
			call                           func(context.Context, *MediaClient) error
		}{
			{name: "image", path: "/images", reply: `{"data":[{"b64_json":"aW1hZ2U="}]}`, call: func(ctx context.Context, c *MediaClient) error {
				_, err := c.GenerateImage(ctx, ImageRequest{Model: policyTestModel, Prompt: "A circle"})
				return err
			}},
			{name: "pinned image", path: "/images", reply: `{"data":[{"b64_json":"aW1hZ2U="}],"usage":{"cost":0.01}}`,
				want: map[string]string{"only": `["maker"]`, "allow_fallbacks": "false"}, call: func(ctx context.Context, c *MediaClient) error {
					request := ImageRequest{Model: policyTestModel, Prompt: "A circle", N: 1}
					_, err := c.GenerateImage(WithImageQuote(ctx, dataPolicyImageQuote(request)), request)
					if deny {
						return err
					}
					if !errors.Is(err, ErrQuoteUnsupported) {
						return fmt.Errorf("expected an unsupported quote: %v", err)
					}
					request.PinMaker("maker")
					_, err = c.GenerateImage(ctx, request)
					return err
				}},
			{name: "bounded chat image", path: "/chat/completions",
				reply: `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,aW1hZ2U="}}]}}],"usage":{"cost":0.01}}`,
				want:  map[string]string{"only": `["maker"]`, "allow_fallbacks": "false", "require_parameters": "true"}, call: func(ctx context.Context, c *MediaClient) error {
					request := ImageRequest{Model: policyTestModel, Prompt: "A circle", N: 1, Resolution: "1K", AspectRatio: "1:1",
						ChatLimit: ChatImageLimit{Provider: "maker", MaxTokens: 2048, USD: 0.04}}
					_, err := c.GenerateImage(WithImageQuote(ctx, dataPolicyImageQuote(request)), request)
					if deny {
						return err
					}
					if !errors.Is(err, ErrQuoteUnsupported) {
						return fmt.Errorf("expected an unsupported quote: %v", err)
					}
					// Quotes are router-only. Exercise the same body builder with this destination.
					_, err = c.generateBoundedChatImage(ctx, request)
					return err
				}},
			{name: "speech", path: "/audio/speech", reply: "audio bytes", call: func(ctx context.Context, c *MediaClient) error {
				_, err := c.Speak(ctx, SpeechRequest{Model: policyTestModel, Input: "hello"})
				return err
			}},
			{name: "transcription", path: "/audio/transcriptions", reply: `{"text":"hello"}`, call: func(ctx context.Context, c *MediaClient) error {
				_, err := c.Transcribe(ctx, TranscriptionRequest{Model: policyTestModel, Filename: "clip.mp3", Data: []byte("audio bytes")})
				return err
			}},
			{name: "video", path: "/videos", reply: `{"id":"job","status":"pending"}`, call: func(ctx context.Context, c *MediaClient) error {
				c.videoWait = func(context.Context, time.Duration) error { return nil }
				_, err := c.GenerateVideo(ctx, VideoRequest{Model: policyTestModel, Prompt: "A circle in motion"})
				return err
			}},
			{name: "music", path: "/chat/completions", contentType: "text/event-stream", reply: musicStream([]byte("music bytes"), "mp3"), call: func(ctx context.Context, c *MediaClient) error {
				_, err := c.GenerateMusic(ctx, MusicRequest{Model: policyTestModel, Prompt: "A piano solo"})
				return err
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				recorded := &capture{}
				config := dataPolicyTransport(t, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if test.name == "video" && r.Method == http.MethodGet {
						if r.ContentLength != 0 {
							t.Errorf("video GET carried a body: %d bytes", r.ContentLength)
						}
						switch {
						case strings.HasSuffix(r.URL.Path, "/videos/job"):
							_, _ = io.WriteString(w, `{"id":"job","status":"completed","unsigned_urls":["/artifact"]}`)
						case r.URL.Path == "/artifact":
							_, _ = io.WriteString(w, "video bytes")
						default:
							http.NotFound(w, r)
						}
						return
					}
					if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/v1"+test.path) {
						t.Errorf("unexpected media request: %s %s", r.Method, r.URL.Path)
						http.NotFound(w, r)
						return
					}
					recorded.record(r)
					if test.contentType != "" {
						w.Header().Set("Content-Type", test.contentType)
					}
					_, _ = io.WriteString(w, test.reply)
				}))
				client, err := NewMediaClient(config)
				if err != nil {
					t.Fatal(err)
				}
				if err := test.call(t.Context(), client); err != nil {
					t.Fatal(err)
				}
				if n := recorded.count(); n != 1 {
					t.Fatalf("sent %d media POSTs, want one", n)
				}
				checkDataPolicyBody(t, recorded.raw[0], deny, test.want)
			})
		}
	})
}

func dataPolicyImageQuote(request ImageRequest) *ImageQuote {
	return &ImageQuote{
		Budget:   &QuoteBudget{ID: "fixture", Model: request.Model, USD: 0.04},
		Endpoint: "maker", Size: request.Resolution, Aspect: request.AspectRatio, OutputCount: 1,
	}
}

func TestEnsureDataCollectionDeny(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       map[string]string
	}{
		{name: "absent", body: `{"size":1e3,"seed":900719925474099312345,"nested":{"seed":900719925474099312345}}`},
		{name: "null", body: `{"provider":null}`},
		{name: "merge", body: `{"provider":{"order":["A","B"],"only":["A"],"ignore":["C"],"sort":"price","allow_fallbacks":false,"require_parameters":true,"max_price":{"prompt":1e3},"data_collection":"allow"}}`,
			want: map[string]string{"order": `["A","B"]`, "only": `["A"]`, "ignore": `["C"]`, "sort": `"price"`, "allow_fallbacks": "false",
				"require_parameters": "true", "max_price": `{"prompt":1e3}`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := ensureDataCollectionDeny([]byte(test.body))
			checkDataPolicyBody(t, got, true, test.want)
			var before, after map[string]json.RawMessage
			if err := json.Unmarshal([]byte(test.body), &before); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(got, &after); err != nil {
				t.Fatal(err)
			}
			delete(before, "provider")
			delete(after, "provider")
			if !maps.EqualFunc(before, after, func(a, b json.RawMessage) bool { return string(a) == string(b) }) {
				t.Fatalf("other values changed: before %s, after %s", test.body, got)
			}
		})
	}
	for _, unchanged := range []string{`{"provider":{"data_collection":"deny"},"model":"test"}`, `[]`, `null`, `{"provider":"string"}`, `{"provider":[]}`, `broken`} {
		body := []byte(unchanged)
		if got := ensureDataCollectionDeny(body); string(got) != unchanged || &got[0] != &body[0] {
			t.Errorf("expected identical bytes and slice for %s, got %s", unchanged, got)
		}
	}
}

func TestWithDeniedDataCollectionCopiesPreferences(t *testing.T) {
	no := false
	prefs := &providerPrefs{Only: []string{"A"}, AllowFallbacks: &no}
	got := withDeniedDataCollection(prefs)
	if got == prefs || prefs.DataCollection != "" || got.DataCollection != "deny" ||
		len(got.Only) != 1 || got.Only[0] != "A" || got.AllowFallbacks == nil || *got.AllowFallbacks {
		t.Fatalf("preferences were changed or lost: original %+v, result %+v", prefs, got)
	}
	body, err := json.Marshal(withDeniedDataCollection(nil))
	if err != nil || string(body) != `{"data_collection":"deny"}` {
		t.Fatalf("empty preferences yielded %s, %v", body, err)
	}
}

// C10: DataPolicyRefusal recognises OpenRouter's data-policy and ZDR refusal phrases.
func TestDataPolicyRefusal(t *testing.T) {
	const simple = "No endpoints found matching your data policy"
	const zdrPolicy = "No endpoints found matching your data policy (Zero Data Retention)."
	const zdrOnly = "No endpoints found that support Zero Data Retention"
	const guarded = "0 endpoints out of 1 requested are available matching your guardrail restrictions and data policy. " +
		"We removed them for the following reasons (an endpoint may have matched multiple reasons):\n" +
		"Paid model training violation (account settings): 1 endpoint excluded; configurable at https://openrouter.ai/settings/privacy"
	for _, test := range []struct {
		name string
		err  error
		want bool
	}{
		{"short", &APIError{Status: 404, Message: simple, Routing: true}, true},
		{"zdr data policy", &APIError{Status: 404, Message: zdrPolicy, Routing: true}, true},
		{"zdr phrase", &APIError{Status: 404, Message: zdrOnly, Routing: true}, true},
		{"guardrails", &APIError{Status: 404, Message: guarded, Routing: true}, true},
		{"spent ladder", fmt.Errorf("turn ended: %w", &RefusalError{Refusal: &APIError{Status: 404, Message: guarded}}), true},
		{"bad request with body", &APIError{Status: 400, Body: strings.ToUpper(simple)}, true},
		{"message precedes body", &APIError{Status: 404, Message: "Not found", Body: simple}, false},
		{"generic routing refusal", &APIError{Status: 404, Message: "No endpoints found that can handle the requested parameters", Routing: true}, false},
		{"rate limit", &APIError{Status: 429, Message: simple}, false},
		{"payment", &APIError{Status: 402, Message: simple}, false},
		{"nil", nil, false},
		{"unrelated", errors.New(simple), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := DataPolicyRefusal(test.err); got != test.want {
				t.Fatalf("DataPolicyRefusal = %v, want %v", got, test.want)
			}
		})
	}
}

// C2, C3, C5, C10: Requests marked with Google data carry provider.zdr = true
// alongside data_collection = "deny" on openrouter.ai, across chat, document,
// media, hedges, relaxed retries and plan overflows; non-Google and local
// requests never carry zdr.
func TestGoogleDataZDROnWire(t *testing.T) {
	forEachDataPolicyBase(t, func(t *testing.T, cfg Config, deny bool) {
		for _, test := range []struct {
			name string
			want map[string]string
			call func(*testing.T, context.Context, *Client) error
		}{
			{name: "simple", call: func(t *testing.T, ctx context.Context, c *Client) error {
				_, err := c.CompleteWithMessages(ctx, userMessages("hello"))
				return err
			}},
			{name: "rescue arm", want: map[string]string{"only": `["Beta"]`, "allow_fallbacks": "false"}, call: func(t *testing.T, ctx context.Context, c *Client) error {
				_, _, err := c.completeWithMessagesStreaming(withHedgeLane(ctx, "Beta"), nil, userMessages("hello"))
				return err
			}},
			{name: "document", call: func(t *testing.T, ctx context.Context, c *Client) error {
				_, err := c.ParseDocument(ctx, DocumentRequest{Filename: "file.pdf", MediaType: "application/pdf", Data: []byte("fixture"), Engine: DocumentParseNative})
				return err
			}},
		} {
			t.Run(test.name, func(t *testing.T) {
				recorded := &capture{}
				config := dataPolicyTransport(t, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					recorded.record(r)
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, policyTestAnswer)
				}))
				client, err := NewClient(config)
				if err != nil {
					t.Fatal(err)
				}
				if err := test.call(t, WithGoogleData(t.Context()), client); err != nil {
					t.Fatal(err)
				}
				if n := recorded.count(); n != 1 {
					t.Fatalf("sent %d requests, want one", n)
				}
				want := maps.Clone(test.want)
				if want == nil {
					want = map[string]string{}
				}
				if deny {
					want["zdr"] = "true"
				} else if strings.Contains(string(recorded.raw[0]), `"zdr"`) {
					t.Fatalf("non-openrouter request carried zdr: %s", recorded.raw[0])
				}
				checkDataPolicyBody(t, recorded.raw[0], deny, want)
			})
		}

		t.Run("media", func(t *testing.T) {
			recorded := &capture{}
			config := dataPolicyTransport(t, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				recorded.record(r)
				_, _ = io.WriteString(w, `{"data":[{"b64_json":"aW1hZ2U="}]}`)
			}))
			client, err := NewMediaClient(config)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.GenerateImage(WithGoogleData(t.Context()), ImageRequest{Model: policyTestModel, Prompt: "A circle"}); err != nil {
				t.Fatal(err)
			}
			if n := recorded.count(); n != 1 {
				t.Fatalf("sent %d media requests, want one", n)
			}
			var want map[string]string
			if deny {
				want = map[string]string{"zdr": "true"}
			} else if strings.Contains(string(recorded.raw[0]), `"zdr"`) {
				t.Fatalf("non-openrouter media request carried zdr: %s", recorded.raw[0])
			}
			checkDataPolicyBody(t, recorded.raw[0], deny, want)
		})
	})
}

// C10: A relaxed retry, a hedged second request, and a plan overflow onto or
// off openrouter.ai all honour provider.zdr for Google data requests.
func TestGoogleDataZDRSurvivesRelaxedRetryHedgeAndOverflow(t *testing.T) {
	t.Run("relaxed retry", func(t *testing.T) {
		forgetLanes(t)
		recorded := &capture{}
		pinned(t, LanePin{Lane: "Alpha"})
		client, err := NewClient(Config{
			APIKey: "fixture", BaseURL: policyTestRouter, Model: policyTestModel,
			Routing: StaticRouting(RoutingSimple),
			HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				recorded.record(r)
				w.Header().Set("Content-Type", "application/json")
				if recorded.count() == 1 {
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"error":{"message":"No endpoints found matching your routing preferences"}}`)
					return
				}
				_, _ = io.WriteString(w, policyTestAnswer)
			})),
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx := WithGoogleData(WithRole(t.Context(), lanes.RoleTalk))
		if _, err := client.CompleteWithMessages(ctx, userMessages("hello")); err != nil {
			t.Fatal(err)
		}
		if recorded.count() < 2 {
			t.Fatalf("sent %d requests, want initial attempt plus relaxed retry", recorded.count())
		}
		for index, raw := range recorded.raw {
			var req map[string]json.RawMessage
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatalf("attempt %d invalid JSON: %v", index, err)
			}
			var prefs map[string]json.RawMessage
			if err := json.Unmarshal(req["provider"], &prefs); err != nil {
				t.Fatalf("attempt %d missing provider object: %s", index, raw)
			}
			if string(prefs["data_collection"]) != `"deny"` || string(prefs["zdr"]) != "true" {
				t.Fatalf("attempt %d provider = %s, want data_collection=deny and zdr=true", index, req["provider"])
			}
		}
	})

	t.Run("plan overflow", func(t *testing.T) {
		for _, test := range []struct {
			name, from, to string
			wantTo         bool
		}{
			{"onto OpenRouter", "https://example.invalid/v1", policyTestRouter, true},
			{"off OpenRouter", policyTestRouter, "https://example.invalid/v1", false},
		} {
			t.Run(test.name, func(t *testing.T) {
				recorded := &capture{}
				client, err := NewClient(Config{
					APIKey: "fixture", BaseURL: test.from, PlanOverflow: test.to,
					OverflowOnPlanPause: true, Model: policyTestModel, Routing: StaticRouting(RoutingSimple),
					HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						recorded.record(r)
						w.Header().Set("Content-Type", "application/json")
						if strings.HasPrefix(r.URL.String(), test.from+"/") {
							w.WriteHeader(http.StatusTooManyRequests)
							_, _ = io.WriteString(w, `{"error":{"code":"1316","message":"Insufficient balance for extra usage"}}`)
							return
						}
						_, _ = io.WriteString(w, policyTestAnswer)
					})),
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := client.CompleteWithMessages(WithGoogleData(t.Context()), userMessages("hello")); err != nil {
					t.Fatal(err)
				}
				if n := recorded.count(); n != 2 {
					t.Fatalf("sent %d requests, want plan request and overflow", n)
				}
				for index, onOpenRouter := range []bool{!test.wantTo, test.wantTo} {
					if onOpenRouter {
						checkDataPolicyBody(t, recorded.raw[index], true, map[string]string{"zdr": "true"})
					} else {
						checkDataPolicyBody(t, recorded.raw[index], false, nil)
						if strings.Contains(string(recorded.raw[index]), `"zdr"`) {
							t.Fatalf("non-openrouter request %d kept zdr: %s", index, recorded.raw[index])
						}
					}
				}
			})
		}
	})
}

// C3, C7: A Google-data request to openrouter.ai fails closed before transport
// when the final body cannot carry both provider.zdr = true and
// provider.data_collection = "deny" (chat/document send and media send).
// Non-Google and local requests are unchanged.
func TestGoogleDataFailClosedWhenZDRCannotBeSet(t *testing.T) {
	unrewritable := []struct {
		name string
		body string
	}{
		{"array body", `[]`},
		{"null body", `null`},
		{"invalid json", `broken`},
		{"provider string", `{"model":"deepseek/deepseek-v4.1-flash","provider":"string"}`},
		{"provider array", `{"model":"deepseek/deepseek-v4.1-flash","provider":[]}`},
		{"provider number", `{"model":"deepseek/deepseek-v4.1-flash","provider":42}`},
	}

	t.Run("chat and document send path", func(t *testing.T) {
		recorded := &capture{}
		client, err := NewClient(Config{
			APIKey: "fixture", BaseURL: policyTestRouter, Model: policyTestModel,
			Routing: StaticRouting(RoutingSimple),
			HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				recorded.record(r)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, policyTestAnswer)
			})),
		})
		if err != nil {
			t.Fatal(err)
		}
		meta := &ai.Request{Model: policyTestModel}
		for _, tc := range unrewritable {
			t.Run(tc.name, func(t *testing.T) {
				resp, err := client.send(WithGoogleData(t.Context()), meta, callKnobs{}, []byte(tc.body), false)
				if resp != nil {
					_ = resp.Body.Close()
				}
				if !errors.Is(err, ErrGoogleZDRRequired) {
					t.Fatalf("C3 send(%s) err = %v, want ErrGoogleZDRRequired", tc.name, err)
				}
			})
		}
		if got := recorded.count(); got != 0 {
			t.Fatalf("C3 fail-closed chat/document path sent %d requests to server, want 0", got)
		}

		// C7: Without Google data, non-rewritable bodies still do not trigger ErrGoogleZDRRequired.
		if _, err := client.newHTTPRequestAt(t.Context(), meta, []byte(`{"provider":"string"}`), false, policyTestRouter); err != nil {
			t.Fatalf("C7 non-Google request unexpectedly failed: %v", err)
		}
	})

	t.Run("media send path", func(t *testing.T) {
		recorded := &capture{}
		client, err := NewMediaClient(Config{
			APIKey: "fixture", BaseURL: policyTestRouter, Model: policyTestModel,
			Routing: StaticRouting(RoutingSimple),
			HTTPClient: handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				recorded.record(r)
				_, _ = io.WriteString(w, `{"data":[{"b64_json":"aW1hZ2U="}]}`)
			})),
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range unrewritable {
			t.Run(tc.name, func(t *testing.T) {
				resp, err := client.do(WithGoogleData(t.Context()), "/images", []byte(tc.body), policyTestModel)
				if resp != nil {
					_ = resp.Body.Close()
				}
				if !errors.Is(err, ErrGoogleZDRRequired) {
					t.Fatalf("C3 media do(%s) err = %v, want ErrGoogleZDRRequired", tc.name, err)
				}
			})
		}
		if got := recorded.count(); got != 0 {
			t.Fatalf("C3 fail-closed media path sent %d requests to server, want 0", got)
		}
	})

	t.Run("SafeModelError preserves ErrGoogleZDRRequired on transient context", func(t *testing.T) {
		ctx := WithTransientMessages(t.Context())
		if got := SafeModelError(ctx, ErrGoogleZDRRequired); !errors.Is(got, ErrGoogleZDRRequired) {
			t.Fatalf("C3 SafeModelError hid ErrGoogleZDRRequired: got %v", got)
		}
	})
}

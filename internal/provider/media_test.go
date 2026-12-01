package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func TestMediaClientUsesVerifiedImageAndSpeechWireShapes(t *testing.T) {
	var paths []string
	client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.URL.Path)
		if request.Header.Get("Authorization") != "Bearer media-key" {
			t.Errorf("auth = %q", request.Header.Get("Authorization"))
		}
		var body map[string]any
		_ = json.NewDecoder(request.Body).Decode(&body)
		switch request.URL.Path {
		case "/api/v1/images":
			if body["model"] != "paint/model" || body["prompt"] != "a harbor" || body["output_format"] != "png" {
				t.Errorf("image body = %+v", body)
			}
			writer.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(writer, `{"data":[{"b64_json":"aW1hZ2U=","media_type":"image/png"}],"usage":{"cost":0.25}}`)
		case "/api/v1/audio/speech":
			if body["model"] != "voice/model" || body["input"] != "hello" || body["response_format"] != "mp3" {
				t.Errorf("speech body = %+v", body)
			}
			writer.Header().Set("X-OpenRouter-Cost", "0.03")
			_, _ = writer.Write([]byte("mp3 bytes"))
		default:
			http.NotFound(writer, request)
		}
	}))
	media, err := NewMediaClient(Config{APIKey: "media-key", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	image, err := media.GenerateImage(context.Background(), ImageRequest{Model: "paint/model", Prompt: "a harbor"})
	if err != nil || len(image.Data) != 1 || image.Usage == nil || image.Usage.Cost == nil || *image.Usage.Cost != 0.25 {
		t.Fatalf("image = %+v err=%v", image, err)
	}
	speech, err := media.Speak(context.Background(), SpeechRequest{Model: "voice/model", Input: "hello", Voice: "alloy"})
	if err != nil || string(speech.Audio) != "mp3 bytes" || speech.Usage == nil || speech.Usage.Cost == nil || *speech.Usage.Cost != 0.03 {
		t.Fatalf("speech = %+v err=%v", speech, err)
	}
	if strings.Join(paths, ",") != "/api/v1/images,/api/v1/audio/speech" {
		t.Fatalf("paths = %v", paths)
	}
}

func TestSpeechCallIsWrittenToTheCallLogWithItsCost(t *testing.T) {
	read := loggingTo(t)
	client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("X-OpenRouter-Cost", "0.03")
		_, _ = io.WriteString(writer, "mp3 bytes")
	}))
	media, err := NewMediaClient(Config{
		APIKey: "media-key", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := media.Speak(context.Background(), SpeechRequest{Model: "voice/model", Input: "hello"}); err != nil {
		t.Fatal(err)
	}
	done := ended(read())
	if len(done) != 1 || done[0].Tag != "media" || done[0].Model != "voice/model" || done[0].Cost != 0.03 {
		t.Fatalf("speech call log = %+v, want one media row with its cost", done)
	}
}

// The image endpoint validates input_references as an array of OBJECTS, and it
// says so by refusing the whole render: a bare data URL comes back as
// `{"expected":"object","code":"invalid_type","path":["input_references",0]}`
// and nothing is drawn. Text-to-image never touches the field, so the break was
// invisible until somebody asked for an edit of a picture they already had.
//
// This test reads the BYTES ON THE WIRE rather than the Go struct, because the
// struct is exactly what was wrong: the shape has to be pinned where the
// endpoint reads it.
func TestImageReferencesRideAsObjectsOnTheWire(t *testing.T) {
	var body map[string]any
	client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_ = json.NewDecoder(request.Body).Decode(&body)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(writer, `{"data":[{"b64_json":"aW1hZ2U=","media_type":"image/png"}]}`)
	}))
	media, err := NewMediaClient(Config{APIKey: "media-key", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := media.GenerateImage(context.Background(), ImageRequest{
		Model: "paint/model", Prompt: "now in colour",
		InputReferences: []ImageReference{NewImageReference("data:image/png;base64,c2tldGNo")},
	}); err != nil {
		t.Fatalf("GenerateImage: %v", err)
	}

	references, _ := body["input_references"].([]any)
	if len(references) != 1 {
		t.Fatalf("input_references = %+v, want one entry", body["input_references"])
	}
	envelope, isObject := references[0].(map[string]any)
	if !isObject {
		t.Fatalf("input_references[0] = %T (%v), want an object — a string is refused with "+
			"\"expected object, received string\"", references[0], references[0])
	}
	if envelope["type"] != "image_url" {
		t.Fatalf("reference type = %v, want image_url", envelope["type"])
	}
	url, _ := envelope["image_url"].(map[string]any)
	if url == nil || url["url"] != "data:image/png;base64,c2tldGNo" {
		t.Fatalf("reference image_url = %+v", envelope["image_url"])
	}
	// A frame type is the VIDEO endpoint's slot alone; an image reference must
	// not carry an empty one into a request that has no notion of frames.
	if _, present := envelope["frame_type"]; present {
		t.Fatalf("image reference carried a frame_type: %+v", envelope)
	}

	// And a request with no references does not send the key at all, so a plain
	// text-to-image call still reaches models that reject an empty array.
	body = nil
	if _, err := media.GenerateImage(context.Background(), ImageRequest{Model: "paint/model", Prompt: "a harbor"}); err != nil {
		t.Fatalf("GenerateImage without references: %v", err)
	}
	if _, present := body["input_references"]; present {
		t.Fatalf("a reference-free request still sent input_references: %+v", body)
	}
}

// Speech with no voice named, which is what a TTS model that has only one gets.
//
// THIS TEST USED TO BE CALLED "music uses the speech endpoint without voice",
// and it passed for as long as it existed while every real music call failed:
// it asserted that a Lyria slug sent to /audio/speech produced the request we
// meant to send, and never that the endpoint had any music behind it. It does
// not — /music, /audio/music, /audio/generations and /songs are all 404, and
// composing is streaming chat completions (music.go, music_test.go). What the
// test actually covers is the voiceless speech request, so that is what it is
// now named after.
func TestSpeechOmitsTheVoiceWhenNoneIsNamed(t *testing.T) {
	client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/api/v1/audio/speech" {
			t.Fatalf("path = %q", request.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(request.Body).Decode(&body)
		if body["model"] != "talk/model" || body["input"] != "glass bells at dawn" || body["response_format"] != "mp3" {
			t.Fatalf("speech body = %+v", body)
		}
		if _, present := body["voice"]; present {
			t.Fatalf("speech body included an empty voice: %+v", body)
		}
		writer.Header().Set("X-OpenRouter-Cost", "0.04")
		_, _ = writer.Write([]byte("audio bytes"))
	}))
	media, err := NewMediaClient(Config{APIKey: "media-key", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	clip, err := media.Speak(context.Background(), SpeechRequest{
		Model: "talk/model", Input: "glass bells at dawn", ResponseFormat: "mp3",
	})
	if err != nil || string(clip.Audio) != "audio bytes" || clip.Usage == nil || clip.Usage.Cost == nil || *clip.Usage.Cost != 0.04 {
		t.Fatalf("speech = %+v err=%v", clip, err)
	}
}

func TestGenerateVideoSubmitsPollsAndDownloadsWithoutSleeping(t *testing.T) {
	states := []string{"pending", "in_progress", "completed"}
	polls := 0
	var delays []time.Duration
	client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodPost && request.URL.Path == "/api/v1/videos":
			var body map[string]any
			_ = json.NewDecoder(request.Body).Decode(&body)
			if body["model"] != "motion/model" || body["prompt"] != "a quiet harbor" || body["duration"] != float64(8) ||
				body["resolution"] != "720p" || body["aspect_ratio"] != "16:9" {
				t.Errorf("video body = %+v", body)
			}
			frames, _ := body["frame_images"].([]any)
			if len(frames) != 2 || frames[0].(map[string]any)["frame_type"] != "first_frame" ||
				frames[1].(map[string]any)["frame_type"] != "last_frame" {
				t.Errorf("frame images = %+v", frames)
			}
			_, _ = io.WriteString(writer, `{"id":"job-1","polling_url":"/api/v1/videos/job-1","status":"pending"}`)
		case request.Method == http.MethodGet && request.URL.Path == "/api/v1/videos/job-1":
			if request.Header.Get("Authorization") != "Bearer media-key" {
				t.Errorf("poll auth = %q", request.Header.Get("Authorization"))
			}
			status := states[polls]
			polls++
			if status == "completed" {
				_, _ = io.WriteString(writer, `{"id":"job-1","status":"completed","unsigned_urls":["https://files.example/video.mp4"],"usage":{"cost":1.25}}`)
			} else {
				_, _ = io.WriteString(writer, `{"id":"job-1","status":"`+status+`"}`)
			}
		case request.Method == http.MethodGet && request.URL.Host == "files.example":
			if request.Header.Get("Authorization") != "" {
				t.Errorf("bearer credential leaked to download host")
			}
			_, _ = writer.Write([]byte("mp4 bytes"))
		default:
			http.NotFound(writer, request)
		}
	}))
	media, err := NewMediaClient(Config{APIKey: "media-key", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
	media.videoNow = func() time.Time { return now }
	media.videoWait = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		now = now.Add(delay)
		return nil
	}
	response, err := media.GenerateVideo(context.Background(), VideoRequest{
		Model: "motion/model", Prompt: "a quiet harbor", Duration: 8, Resolution: "720p", AspectRatio: "16:9",
		FrameImages: []ImageReference{
			{Type: "image_url", ImageURL: ImageReferenceURL{URL: "data:image/png;base64,Zmlyc3Q="}, FrameType: "first_frame"},
			{Type: "image_url", ImageURL: ImageReferenceURL{URL: "data:image/png;base64,bGFzdA=="}, FrameType: "last_frame"},
		},
	})
	if err != nil || string(response.Video) != "mp4 bytes" || response.Usage == nil || response.Usage.Cost == nil || *response.Usage.Cost != 1.25 {
		t.Fatalf("video = %+v err=%v", response, err)
	}
	if polls != 3 || len(delays) != 3 || delays[0] != 5*time.Second || delays[1] != 10*time.Second || delays[2] != 20*time.Second {
		t.Fatalf("polls = %d delays = %v", polls, delays)
	}
}

// THE CREDENTIAL IS HOST-SCOPED, and both directions are pinned — the test
// above holds the withholding half (an off-site storage host never sees the
// key), and this one holds the half that was missing.
//
// OpenRouter answers a completed job with a SAME-ORIGIN content URL, and that
// endpoint requires the bearer like every other endpoint on the host. The
// download went out unauthenticated, came back
// 401 `No cookie auth credentials found`, and a render that had already
// succeeded and already been paid for reached the model as a failure. A test
// that only ever served the artifact from another host could not see it.
func TestVideoDownloadSendsTheKeyToTheRoutersOwnContentURLAndNowhereElse(t *testing.T) {
	for _, want := range []struct {
		name       string
		unsigned   string
		authorized bool
	}{
		{"the router's own content endpoint", "https://openrouter.example/api/v1/videos/job-1/content?index=0", true},
		{"a relative content path on the router", "/api/v1/videos/job-1/content?index=0", true},
		{"genuinely off-site object storage", "https://files.example/video.mp4", false},
		// A look-alike host must not be read as the router's own: the test is
		// the whole host and never a prefix of it.
		{"a host that merely starts with the router's name", "https://openrouter.example.evil.test/video.mp4", false},
	} {
		t.Run(want.name, func(t *testing.T) {
			var sawAuth string
			var downloaded bool
			client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				switch {
				case request.Method == http.MethodPost && request.URL.Path == "/api/v1/videos":
					_, _ = io.WriteString(writer, `{"id":"job-1","status":"completed","unsigned_urls":["`+want.unsigned+`"]}`)
				default:
					downloaded = true
					sawAuth = request.Header.Get("Authorization")
					_, _ = writer.Write([]byte("mp4 bytes"))
				}
			}))
			media, err := NewMediaClient(Config{APIKey: "media-key", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
			if err != nil {
				t.Fatal(err)
			}
			response, err := media.GenerateVideo(context.Background(), VideoRequest{Model: "motion/model", Prompt: "a quiet harbor"})
			if err != nil || string(response.Video) != "mp4 bytes" {
				t.Fatalf("video = %+v err = %v", response, err)
			}
			if !downloaded {
				t.Fatal("the artifact was never downloaded")
			}
			switch {
			case want.authorized && sawAuth != "Bearer media-key":
				t.Fatalf("the router's own content URL was fetched with auth %q — a 401 lands a paid render as a failure", sawAuth)
			case !want.authorized && sawAuth != "":
				t.Fatalf("bearer credential leaked to %s (auth %q)", want.unsigned, sawAuth)
			}
		})
	}
}

func TestGenerateVideoFailureAndTimeout(t *testing.T) {
	t.Run("failure detail", func(t *testing.T) {
		client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method == http.MethodPost {
				_, _ = io.WriteString(writer, `{"id":"job-fail","status":"pending"}`)
				return
			}
			_, _ = io.WriteString(writer, `{"id":"job-fail","status":"failed","error":{"code":"policy","message":"content was refused"}}`)
		}))
		media, _ := NewMediaClient(Config{APIKey: "k", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
		media.videoWait = func(context.Context, time.Duration) error { return nil }
		_, err := media.GenerateVideo(context.Background(), VideoRequest{Model: "motion/model", Prompt: "prompt"})
		if err == nil || !strings.Contains(err.Error(), "policy: content was refused") {
			t.Fatalf("failure = %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		polls := 0
		client := handlerClient(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Method == http.MethodPost {
				_, _ = io.WriteString(writer, `{"id":"job-slow","status":"pending"}`)
				return
			}
			polls++
			_, _ = io.WriteString(writer, `{"id":"job-slow","status":"pending"}`)
		}))
		media, _ := NewMediaClient(Config{APIKey: "k", BaseURL: "https://openrouter.example/api/v1", HTTPClient: client})
		now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
		media.videoNow = func() time.Time { return now }
		media.videoWait = func(_ context.Context, delay time.Duration) error { now = now.Add(delay); return nil }
		media.videoTimeout = 12 * time.Second
		_, err := media.GenerateVideo(context.Background(), VideoRequest{Model: "motion/model", Prompt: "prompt"})
		if !errors.Is(err, ErrVideoTimeout) || polls != 1 {
			t.Fatalf("timeout = %v polls=%d", err, polls)
		}
	})
}

func TestBoundedChatImageSendsTheQuotedLimitAndKeepsTheCharge(t *testing.T) {
	var calls int
	client := handlerClient(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request struct {
			Model      string            `json:"model"`
			MaxTokens  int               `json:"max_tokens"`
			N          int               `json:"n"`
			Modalities []string          `json:"modalities"`
			Provider   providerPrefs     `json:"provider"`
			Config     map[string]string `json:"image_config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/api/v1/chat/completions" || request.Model != "fixture/image" ||
			request.MaxTokens != 2048 || request.N != 1 || strings.Join(request.Modalities, ",") != "image" ||
			strings.Join(request.Provider.Only, ",") != "quoted-route" || request.Provider.AllowFallbacks == nil || *request.Provider.AllowFallbacks ||
			request.Provider.RequireParameters == nil || !*request.Provider.RequireParameters ||
			request.Config["image_size"] != "1K" || request.Config["aspect_ratio"] != "1:1" {
			t.Errorf("bounded generation request = %+v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,aW1hZ2U="}}]}}],"usage":{"cost":0.034}}`)
	}))
	media, err := NewMediaClient(Config{APIKey: "test-key", BaseURL: "https://openrouter.ai/api/v1", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	r := ImageRequest{
		Model: "fixture/image", Prompt: "A circle", N: 1, Resolution: "1K", AspectRatio: "1:1",
		ChatLimit: ChatImageLimit{Provider: "quoted-route", MaxTokens: 2048, USD: 0.04},
	}
	quoted := func() context.Context {
		return WithImageQuote(context.Background(), &ImageQuote{
			Budget:   &QuoteBudget{ID: "quote", Model: r.Model, USD: r.ChatLimit.USD},
			Endpoint: r.ChatLimit.Provider, Size: r.Resolution, Aspect: r.AspectRatio, OutputCount: 1,
		})
	}
	if _, err := media.GenerateImage(context.Background(), r); !errors.Is(err, ErrQuoteUnsupported) || calls != 0 {
		t.Fatalf("unquoted generation reached the provider: calls=%d, error=%v", calls, err)
	}
	out, err := media.GenerateImage(quoted(), r)
	if err != nil || len(out.Data) != 1 || out.Usage == nil || out.Usage.Cost == nil || *out.Usage.Cost != 0.034 {
		t.Fatalf("generation = %+v, %v", out, err)
	}
	r.ChatLimit.USD = 0.03
	out, err = media.GenerateImage(quoted(), r)
	if err == nil || len(out.Data) != 0 || out.Usage == nil || out.Usage.Cost == nil || *out.Usage.Cost != 0.034 {
		t.Fatalf("over-quote result = %+v, %v", out, err)
	}
	r.N = 2
	if _, err := media.GenerateImage(quoted(), r); err == nil || calls != 2 {
		t.Fatalf("more than one image reached the provider: calls=%d, error=%v", calls, err)
	}
}

func TestBoundedChatImageKeepsChargedErrorReceipts(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		body, header string
		readErr      error
		length       int64
	}{
		{"non-success", 429, `{"error":{"message":"busy"},"usage":{"cost":0.09}}`, "", nil, 0},
		{"malformed-image", 200, `{"choices":{},"usage":{"cost":0.09}}`, "", nil, 0},
		{"truncated-after-usage", 200, `{"usage":{"cost":0.09},"choices":[`, "", nil, 0},
		{"malformed-json", 200, `{"choices":`, "0.09", nil, 0},
		{"read-error", 200, "", "0.09", io.ErrUnexpectedEOF, 0},
		{"read-timeout", 200, "", "0.09", context.DeadlineExceeded, 0},
		{"read-error-with-usage", 200, `{"usage":{"cost":0.09}}`, "", io.ErrUnexpectedEOF, 0},
		{"read-canceled", 200, "", "0.09", context.Canceled, 0},
		{"oversize", 200, "", "0.09", nil, maxMediaResponseBytes + 1},
		{"redirect", 302, "https://other.test/redirect", "0.09", nil, 0},
		{"malformed-redirect", 302, "http://[invalid", "0.09", nil, 0},
		{"partial-usage", 200, `{"usage":{"cost":0.09,"prompt_tokens":"bad"}}`, "", nil, 0},
		{"invalid-body-cost", 429, `{"usage":{"cost":-1}}`, "0.09", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				var body io.Reader = strings.NewReader(tc.body)
				if tc.readErr != nil {
					body = io.MultiReader(body, iotest.ErrReader(tc.readErr))
				}
				headers := make(http.Header)
				headers.Set("X-OpenRouter-Cost", tc.header)
				if tc.status == 302 {
					headers.Set("Location", tc.body)
				}
				return &http.Response{StatusCode: tc.status, ContentLength: tc.length, Header: headers, Body: io.NopCloser(body)}, nil
			})}
			media, err := NewMediaClient(Config{APIKey: "test-key", BaseURL: "https://openrouter.ai/api/v1", HTTPClient: client})
			if err != nil {
				t.Fatal(err)
			}
			r := ImageRequest{Model: "fixture/image", Prompt: "A circle", N: 1, Resolution: "1K", AspectRatio: "1:1",
				ChatLimit: ChatImageLimit{Provider: "quoted-route", MaxTokens: 2048, USD: 0.04}}
			ctx := WithImageQuote(context.Background(), &ImageQuote{
				Budget: &QuoteBudget{ID: "quote", Model: r.Model, USD: 0.04}, Endpoint: "quoted-route",
				Size: "1K", Aspect: "1:1", OutputCount: 1,
			})
			out, err := media.GenerateImage(ctx, r)
			if !errors.Is(err, ErrQuoteOverrun) || out == nil || out.Usage == nil || out.Usage.Cost == nil ||
				*out.Usage.Cost != 0.09 || len(out.Data) != 0 {
				t.Fatalf("charged error = %+v, %v", out, err)
			}
		})
	}
}

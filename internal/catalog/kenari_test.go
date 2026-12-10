package catalog

import (
	"context"
	"net/http"
	"testing"
)

// kenariFixture is a Kenari-shaped /models listing: flat `modalities`,
// boolean `reasoning`, numeric micro-IDR pricing with a `free` flag, a
// published `tool_call` answer and an `endpoints` service list. It is the
// shape that, on 2026-12-10, lost 78 of 102 chat models to a type mismatch —
// every row carrying `reasoning: true` failed to unmarshal into OpenRouter's
// reasoning object and was skipped whole. None of these ids is special: the
// fixture proves the PARSER, and the live assertion belongs to a human
// running `codeaf models --refresh` against the real service.
const kenariFixture = `{"data":[
  {"id":"qwen3-8-max","object":"model","owned_by":"qwen","name":"Qwen3.8 Max","endpoints":["chat"],"protocols":["openai-chat"],"modalities":{"input":["text","file"],"output":["text"]},"pricing":{"currency":"IDR","unit":"micro_idr_per_1m_tokens","free":false,"input":null,"output":null}},
  {"id":"qwen3-7-plus","object":"model","owned_by":"qwen","name":"Qwen3.7 Plus","context_length":1000000,"endpoints":["chat"],"protocols":["openai-chat"],"reasoning":true,"tool_call":true,"modalities":{"input":["text"],"output":["text"]},"pricing":{"currency":"IDR","unit":"micro_idr_per_1m_tokens","free":false,"input":0,"output":0}},
  {"id":"plain-chat","object":"model","owned_by":"example","name":"Plain Chat","reasoning":false,"tool_call":false,"modalities":{"input":["text"],"output":["text"]},"endpoints":["chat"]},
  {"id":"no-meta-chat","object":"model","owned_by":"example","name":"No Meta Chat"},
  {"id":"some-image","object":"model","owned_by":"example","name":"Some Image","endpoints":["images"],"reasoning":false,"tool_call":false,"modalities":{"input":["text"],"output":["image"]},"pricing":{"currency":"IDR","unit":"micro_idr_per_1m_tokens","free":false,"input":0,"output":0}},
  {"id":"some-audio","object":"model","owned_by":"example","name":"Some Audio","endpoints":["audio_speech"],"modalities":{"input":["text"],"output":["audio"]},"pricing":{"currency":"IDR","unit":"micro_idr_per_1m_tokens","free":true,"input":null,"output":null}}
]}`

func kenariClient(t *testing.T, body string) *http.Client {
	t.Helper()
	return catalogClient(t, http.StatusOK, body, nil)
}

// TestAKenariShapedListingKeepsEveryChatRow is the regression for the
// 2026-12-10 incident: a flat listing whose chat rows carry boolean
// `reasoning` must keep ALL of them — chat, reasoning-less and metadata-less
// alike — with ids verbatim, flat modalities read, the published tool answer
// kept beside silence, endpoints kept, and a foreign-currency tariff read as
// price-unknown rather than as a USD figure at the wrong scale.
func TestAKenariShapedListingKeepsEveryChatRow(t *testing.T) {
	c := Load(context.Background(), Options{
		BaseURL: "https://kenari.id/v1", Dir: t.TempDir(),
		HTTPClient: kenariClient(t, kenariFixture),
	})
	rows := c.ModelsNow()
	if len(rows) != 6 {
		t.Fatalf("listing kept %d rows, want all 6", len(rows))
	}
	byID := map[string]Model{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, id := range []string{"qwen3-8-max", "qwen3-7-plus", "plain-chat", "no-meta-chat", "some-image", "some-audio"} {
		if _, ok := byID[id]; !ok {
			t.Errorf("model %q was dropped", id)
		}
	}
	qwen, ok := byID["qwen3-8-max"]
	if !ok {
		t.Fatal("qwen3-8-max missing")
	}
	if qwen.Name != "Qwen3.8 Max" {
		t.Errorf("qwen3-8-max name = %q, want verbatim", qwen.Name)
	}
	if !sliceHolds(qwen.OutputModalities, "text") || !sliceHolds(qwen.InputModalities, "text") {
		t.Errorf("qwen3-8-max modalities = in %v out %v, want flat lists read", qwen.InputModalities, qwen.OutputModalities)
	}
	if !sliceHolds(qwen.Endpoints, "chat") {
		t.Errorf("qwen3-8-max endpoints = %v, want [chat] kept", qwen.Endpoints)
	}
	if !qwen.PriceUnknown {
		t.Error("qwen3-8-max priced: a micro-IDR tariff must read price-unknown, never a USD figure")
	}
	if _, _, known := c.PriceNow("qwen3-8-max"); known {
		t.Error("PriceNow priced qwen3-8-max from a foreign-currency block")
	}
	plus := byID["qwen3-7-plus"]
	if plus.ContextLength != 1000000 {
		t.Errorf("qwen3-7-plus context = %d, want 1000000", plus.ContextLength)
	}
	if !plus.TakesTools() {
		t.Error("qwen3-7-plus TakesTools = false, want the published tool_call yes")
	}
	if plus.ToolCall == nil || !*plus.ToolCall {
		t.Error("qwen3-7-plus ToolCall = nil/false, want a published yes kept as a pointer")
	}
	if !plus.Reasoning.Known {
		t.Error("qwen3-7-plus reasoning = unknown, want the published boolean read")
	}
	if len(plus.Reasoning.Efforts) != 0 {
		t.Errorf("qwen3-7-plus efforts = %v, want none invented from a boolean", plus.Reasoning.Efforts)
	}
	plain := byID["plain-chat"]
	if plain.ToolCall == nil || *plain.ToolCall {
		t.Error("plain-chat ToolCall: a published no must survive as a kept false")
	}
	if plain.TakesTools() {
		t.Error("plain-chat TakesTools = true on a published no")
	}
	if !plain.Reasoning.Known {
		t.Error("plain-chat reasoning = unknown, want the published false read")
	}
	silent := byID["no-meta-chat"]
	if silent.ToolCall != nil {
		t.Error("no-meta-chat ToolCall kept a value on silence, want nil")
	}
	if silent.TakesTools() {
		t.Error("no-meta-chat TakesTools = true on silence: capability must not be fabricated")
	}
	if silent.Reasoning.Known {
		t.Error("no-meta-chat reasoning known on silence")
	}
	image := byID["some-image"]
	if !sliceHolds(image.Endpoints, "images") {
		t.Errorf("some-image endpoints = %v, want [images] kept", image.Endpoints)
	}
	if !image.PriceUnknown {
		t.Error("some-image (numeric IDR prices, free flag false) must still read price-unknown")
	}
	// The endpoints answer is preserved for the chat law, and the media row
	// is SEPARATED from chat by its own published classification.
	if got := chatCapableIDsKenari(rows); len(got) != 4 {
		t.Errorf("chat-classified rows = %v, want the 3 published-chat rows plus the metadata-less row kept for inference", got)
	}
}

func sliceHolds(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// chatCapableIDsKenari mirrors the picker's first rung for this test: a row
// is chat-capable when its endpoints name chat, when it published no
// endpoints at all (silence is preserved for the modality rungs), and never
// when its endpoints name only a media service.
func chatCapableIDsKenari(rows []Model) []string {
	var out []string
	for _, row := range rows {
		if len(row.Endpoints) == 0 {
			out = append(out, row.ID)
			continue
		}
		if sliceHolds(row.Endpoints, "chat") {
			out = append(out, row.ID)
		}
	}
	return out
}

// TestAPriceBlockInNumbersWithoutACurrencyStillPrices pins the boundary the
// foreign-currency rule draws: a listing that publishes bare numbers and
// names no currency is read as USD exactly as a string-priced one is. Only a
// NAMED foreign currency demotes a row.
func TestAPriceBlockInNumbersWithoutACurrencyStillPrices(t *testing.T) {
	body := `{"data":[{"id":"bare/numbers","context_length":8192,"pricing":{"prompt":0.000001,"completion":0.000002}}]}`
	c := Load(context.Background(), Options{
		BaseURL: "https://example.test/v1", Dir: t.TempDir(),
		HTTPClient: kenariClient(t, body),
	})
	row, ok := c.Model("bare/numbers")
	if !ok {
		t.Fatal("bare/numbers missing")
	}
	if row.PriceUnknown {
		t.Error("bare/numbers price-unknown on published numbers with no currency word")
	}
	if row.PromptPrice != 0.000001 || row.CompletionPrice != 0.000002 {
		t.Errorf("bare/numbers = %v/%v, want the published figures", row.PromptPrice, row.CompletionPrice)
	}
}

// TestADriftedFieldCostsTheFieldNotTheRow pins per-field tolerance: a row
// whose reasoning block is a shape nobody has met keeps its id, name and
// modalities, and loses only the reasoning reading.
func TestADriftedFieldCostsTheFieldNotTheRow(t *testing.T) {
	body := `{"data":[{"id":"drifted/row","name":"Drifted","reasoning":{"weird":[1,2,3]},"modalities":{"input":["text"],"output":["text"]},"endpoints":["chat"]}]}`
	c := Load(context.Background(), Options{
		BaseURL: "https://example.test/v1", Dir: t.TempDir(),
		HTTPClient: kenariClient(t, body),
	})
	row, ok := c.Model("drifted/row")
	if !ok {
		t.Fatal("drifted/row was dropped whole on one drifted field")
	}
	if row.Name != "Drifted" {
		t.Errorf("drifted/row name = %q, want kept", row.Name)
	}
	if !sliceHolds(row.OutputModalities, "text") {
		t.Errorf("drifted/row output = %v, want [text] kept", row.OutputModalities)
	}
}

// TestTheCatalogNeverLosesARowToADuplicateResend pins dedupe by literal id:
// a listing that repeats a row keeps one copy, exactly as written.
func TestTheCatalogNeverLosesARowToADuplicateResend(t *testing.T) {
	body := `{"data":[{"id":"twice/row","endpoints":["chat"]},{"id":"twice/row","endpoints":["chat"]}]}`
	c := Load(context.Background(), Options{
		BaseURL: "https://example.test/v1", Dir: t.TempDir(),
		HTTPClient: kenariClient(t, body),
	})
	if got := len(c.ModelsNow()); got != 1 {
		t.Errorf("rows = %d, want one deduped row", got)
	}
}

package modelsource

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAServiceNameThatCollidesWithAModelAuthorGetsASuggestion(t *testing.T) {
	suggestion, collided := Collides(" DeepSeek ", []string{"openrouter"}, []string{"deepseek", "qwen"})
	if !collided || suggestion != "DeepSeek-direct" {
		t.Fatalf("collision = %t, suggestion = %q", collided, suggestion)
	}
	suggestion, collided = Collides("deepseek", []string{"deepseek-direct", "deepseek-direct-2"}, []string{"DEEPSEEK"})
	if !collided || suggestion != "deepseek-direct-3" {
		t.Fatalf("numbered collision = %t, suggestion = %q", collided, suggestion)
	}
}

// THE HOST'S SLUG IS WHAT THE PERSON READS, INCLUDING FOR AN IP LITERAL. The
// talk surface and config both pass url.Hostname() here — brackets already
// stripped — so an IPv6 literal's :: arrives as dashes and dash-trimming used
// to leave "1" for ::1. A host that held a colon and now reads digits and
// dashes alone carries the ipv6- prefix; a hostname keeps collapsing to its
// last label's letters.
func TestSourceSlugSpellsAnIPHostDashesNotDots(t *testing.T) {
	for _, row := range []struct {
		host, want string
	}{
		{"127.0.0.1", "127-0-0-1"},
		{"::1", "ipv6-1"},
		{"fe80::1", "fe80-1"},
		{"2001:db8::8a2e:370:7334", "2001-db8-8a2e-370-7334"},
		// An IPv6 literal arriving with its brackets still on is read whole.
		{"[::1]", "ipv6-1"},
		// A zone id names the interface, not the host, and is cut first.
		{"fe80::1%eth0", "fe80-1"},
		// A bare "::" reduces to no host word at all.
		{"::", CustomID},
		// A hostname is not an IP literal and keeps the old collapsing: last
		// label's letters and digits, everything else one dash.
		{"api.deepseek.com", "deepseek"},
		{"mybox.local", "mybox"},
		{"MYBOX.local", "mybox"},
		{"", "custom"},
	} {
		if got := SourceSlug(row.host); got != row.want {
			t.Errorf("SourceSlug(%q) = %q, want %q", row.host, got, row.want)
		}
	}
}

// ADDRESSHOST IS THE STEP BEFORE THE SLUG, and its fallback is the reason a
// bare host typed with no scheme still answers a usable name: url.Parse reads
// mybox.local:9001 as a scheme and an opaque path and has no Hostname at all,
// so the raw trimmed text is what carries. config's mint and the chat
// surface's two name defaults all take this one road.
func TestAddressHostAnswersTheHostOrTheTextItWasGiven(t *testing.T) {
	for _, row := range []struct {
		address, want string
	}{
		{"http://api.deepseek.com/v1", "api.deepseek.com"},
		{"  https://mybox.local:9001/v1  ", "mybox.local"},
		{"http://127.0.0.1:9001/v1", "127.0.0.1"},
		{"http://[::1]:9001/v1", "::1"},
		// NO SCHEME, NO HOSTNAME: the trimmed text itself is the answer, and
		// the slug reads a name off it.
		{"mybox.local", "mybox.local"},
		{"mybox.local:9001", "mybox.local:9001"},
		{"  mybox.local  ", "mybox.local"},
		{"", ""},
	} {
		if got := AddressHost(row.address); got != row.want {
			t.Errorf("AddressHost(%q) = %q, want %q", row.address, got, row.want)
		}
	}
	// The pair is what every caller uses: the host's own slug is the name a
	// new connection defaults to.
	if got := SourceSlug(AddressHost("http://api.deepseek.com/v1")); got != "deepseek" {
		t.Errorf("the address default named %q", got)
	}
	if got := SourceSlug(AddressHost("mybox.local")); got != "mybox" {
		t.Errorf("the schemeless address default named %q", got)
	}
}

// THE MINTED ID IS PLAIN PERSISTENCE VOCABULARY: a written name collapses to
// lowercase letters and digits, every other run one dash, edges trimmed, and
// a name with nothing left answers connection.
func TestIDWordSpellsAPlainWordForTheMintedId(t *testing.T) {
	for _, row := range []struct {
		written, want string
	}{
		{"homelab", "homelab"},
		{"My Lab", "my-lab"},
		{"a..b__c", "a-b-c"},
		{"-edge-", "edge"},
		{"\u7814\u7a76", "connection"},
		{"Lab 2", "lab-2"},
	} {
		if got := IDWord(row.written); got != row.want {
			t.Errorf("IDWord(%q) = %q, want %q", row.written, got, row.want)
		}
	}
}

func TestUnqualifiedIdsStayOnTheDefaultService(t *testing.T) {
	defaultService := Connected{Source: DefaultSource("https://router.example/v1"), Key: "router-key", Address: "https://router.example/v1"}
	direct := Connected{Source: Source{ID: "deepseek", Written: "deepseek-direct"}, Key: "direct-key", Address: "https://direct.example/v1"}
	services := NewSet(defaultService, direct)

	for _, model := range []string{"~deepseek/deepseek-v4-flash-latest", "qwen/qwen3-asr-flash-2026-02-10", "gpt-oss:20b"} {
		service, bare := services.For(model)
		if service.Source.ID != DefaultID || bare != model {
			t.Errorf("For(%q) = %q, %q", model, service.Source.ID, bare)
		}
	}
	service, bare := services.For(" DEEPSEEK-DIRECT/deepseek-chat ")
	if service.Source.ID != "deepseek" || bare != "deepseek-chat" {
		t.Fatalf("qualified = %q, %q", service.Source.ID, bare)
	}
}

// THE GO SUBSCRIPTION'S KEYS DO NOT START WITH sk-. The shared OpenAI-shaped
// rule refused every real key before the connect check made a request.
func TestTheOpenCodeGoKeyRuleAcceptsItsOwnPrefix(t *testing.T) {
	for _, key := range []string{"oc_sk_opencode-0123456789abcdef", " oc_sk_x "} {
		if !LooksLikeOpenCodeKey(key) {
			t.Errorf("LooksLikeOpenCodeKey(%q) refused a Go key", key)
		}
	}
	for _, key := range []string{"", "oc_sk_", "sk-opencode-0123456789", "oc_sk_key with space"} {
		if LooksLikeOpenCodeKey(key) {
			t.Errorf("LooksLikeOpenCodeKey(%q) accepted a wrong shape", key)
		}
	}
}

func TestVendoredRowsCarryTheCodexServiceInItsDecidedPlace(t *testing.T) {
	// C12: Codex is a model service whose models are qualified on every surface.
	rows := Vendored()
	want := []string{"deepseek", "z-ai", "moonshot", "minimax", "qwen", "aiand", "codex", "ollama", "custom", "claude-code", "opencode-go", "aimlapi"}
	// The established order stays fixed, but an appended provider is welcome.
	if len(rows) < len(want) {
		t.Fatalf("vendored rows = %d, want at least %d", len(rows), len(want))
	}
	for i := range want {
		if rows[i].ID != want[i] {
			t.Errorf("row %d = %q, want %q", i, rows[i].ID, want[i])
		}
		if rows[i].ID != "codex" && rows[i].ID != "claude-code" && rows[i].Probe.Timeout != ProbeTimeout {
			t.Errorf("row %s probe timeout = %s, want %s", rows[i].ID, rows[i].Probe.Timeout, ProbeTimeout)
		}
	}
	// OLLAMA IS NAMED, NEVER COUNTED. A row that may omit its key is a
	// statement about a service, so it is read by identity — an insertion above
	// it moves it down an index without saying anything about it.
	ollama, ok := vendoredByID(rows, "ollama")
	if !ok {
		t.Fatal("the vendored rows name no ollama")
	}
	if !ollama.KeyOptional {
		t.Fatal("only Ollama may omit its key")
	}
	for _, row := range rows {
		if row.ID != "ollama" && row.KeyOptional {
			t.Fatalf("%s unexpectedly accepts a blank key", row.ID)
		}
	}
}

// The AI/ML API row sends its key to one exact host and nowhere else, and is
// a pay-as-you-go row like ai&: no doors, no regions, no optional key.
func TestTheAIMLAPIRowAnswersOnlyAtItsOwnHost(t *testing.T) {
	row, ok := vendoredByID(Vendored(), "aimlapi")
	if !ok {
		t.Fatal("the vendored rows name no aimlapi")
	}
	if row.Name != "AI/ML API" || row.Written != "aimlapi" || row.KeyEnv != "AIMLAPI_API_KEY" {
		t.Fatalf("aimlapi row = name %q written %q key env %q", row.Name, row.Written, row.KeyEnv)
	}
	parsed, err := url.Parse(row.Address)
	if err != nil {
		t.Fatalf("aimlapi address %q: %v", row.Address, err)
	}
	if parsed.Scheme != "https" || parsed.Host != "api.aimlapi.com" || parsed.Path != "/v1" {
		t.Fatalf("aimlapi address = %q, want https://api.aimlapi.com/v1", row.Address)
	}
	if len(row.Doors) != 0 || len(row.Regions) != 0 || row.KeyOptional || row.AddressOwned {
		t.Fatalf("aimlapi row claims doors %v, regions %v, optional key %v or an owned address %v",
			row.Doors, row.Regions, row.KeyOptional, row.AddressOwned)
	}
	// Its keys are not sk- shaped; a shape rule would refuse every real key
	// before the listing probe could answer.
	if row.KeyShape != nil {
		t.Fatal("aimlapi row carries a key shape rule")
	}
}

// vendoredByID finds one vendored row by its own id, the way a caller that
// cares about a service rather than about its position in the table finds it.
func vendoredByID(rows []Source, id string) (Source, bool) {
	for _, row := range rows {
		if row.ID == id {
			return row, true
		}
	}
	return Source{}, false
}

// THE ROWS RECORD THE BEST KNOWN TRUTH, AND OBSERVATION OUTRANKS THE SURVEY.
// This law was written pinning each row to B-provider-landscape.md, which is
// right only until somebody watches the endpoint answer. Z.ai is the worked
// example: the survey calls its /models undocumented, a live run got 200 and
// ten models, and reading the survey's silence as absence is what refused a
// valid key. So a row that has been observed says what was observed, and the
// survey is what the rest are held to until somebody looks.
func TestVendoredListingHintsAndProbeModelsMatchTheProviderSurvey(t *testing.T) {
	want := []struct {
		id         string
		listing    Listing
		probeModel string
		preferred  string
	}{
		{"deepseek", ListingModels, "", "deepseek-v4-pro"},
		// OBSERVED on 2026-09-10 against api.z.ai: 200 and ten models. The row
		// says so rather than repeating the survey's "undocumented", so the
		// hint and the behaviour cannot disagree. glm-5.3-flash stays as the
		// fallback for a region that does not answer, and is the current cheap
		// model rather than the superseded glm-4.6 the first brief named.
		{"z-ai", ListingModels, "glm-5.3-flash", "glm-5.3"},
		// UNOBSERVED. The survey says undocumented, which after Z.ai is known to
		// be weak evidence — but nobody has watched this endpoint, so the hint
		// stays what the survey says and the connect door asks anyway. The
		// survey's old K2 preview is gone and no replacement is guessed: with no
		// unambiguous cheapest current model, deferring proof beats spending on
		// an invented id, which is the mistake this whole law exists about.
		{"moonshot", ListingNone, "kimi-k2.7-code", "kimi-k2.7-code"},
		{"minimax", ListingNone, "MiniMax-M3", "MiniMax-M3"},
		{"qwen", ListingNone, "qwen3.8-flash", "qwen3.7-plus"},
		// OBSERVED on 2026-10-02 with a live key against api.aiand.com, and read
		// again off https://api.aiand.com/v1/api.json: <base>/models answered 200
		// with thirteen models, so the hint is ListingModels rather than a guess.
		// The probe is the cheapest lane that still holds a million tokens
		// ($0.15/$0.25) and the preference the cheapest that also takes a file
		// ($0.15/$0.50) — NOT the flagship, which the manifest answers 200 for and
		// marks `attachment: false`. Both figures are the listing's own.
		{"aiand", ListingModels, "deepseek-ai/deepseek-v4-flash", "zai-org/glm-5.3-flash"},
		{"codex", ListingNone, "", "gpt-5.5"},
		{"ollama", ListingModels, "", ""},
		{"custom", ListingModels, "", ""},
		{"claude-code", ListingNone, "", "sonnet"},
		// /models answers 200 without a bearer and 401 with a bad bearer.
		// The connect check always sends a bearer, so its 200 proves that
		// the key sent was accepted. Chat completions share that root.
		{"opencode-go", ListingModels, "", "glm-5.3"},
		// OBSERVED on 2026-12-08 off https://api.aimlapi.com/v1/models?include=all:
		// both ids are rows of type openai/chat-completions that list tools,
		// vision and streaming. The probe is the cheaper of the two.
		{"aimlapi", ListingModels, "deepseek/deepseek-v4.1-flash", "google/gemini-3.8-flash"},
	}
	// Rows are read by identity, not position: claude-code sits between
	// custom and opencode-go and makes no listing claim this table covers.
	byID := map[string]Source{}
	for _, row := range Vendored() {
		byID[row.ID] = row
	}
	for index, expected := range want {
		row := byID[expected.id]
		if row.ID != expected.id || row.Listing != expected.listing || row.ProbeModel != expected.probeModel || row.Preferred != expected.preferred {
			t.Errorf("row %d = id %q listing %v probe %q preferred %q, want %q %v %q %q",
				index, row.ID, row.Listing, row.ProbeModel, row.Preferred,
				expected.id, expected.listing, expected.probeModel, expected.preferred)
		}
		if row.ID != "codex" && row.ID != "claude-code" && (row.Probe.Method != "GET" || row.Probe.Address != "/models") {
			t.Errorf("row %s does not try the listing first: %+v", row.ID, row.Probe)
		}
	}
}

func TestThePreferredModelIsThePlanDoorsFirstDocumentedId(t *testing.T) {
	source := Source{Preferred: "vendor-wide"}
	door := Door{Models: []string{"plan-first", "plan-second"}}
	if got := source.PreferredModel(door, []string{"listed-first", "vendor-wide"}); got != "plan-first" {
		t.Fatalf("preferred model = %q, want the plan door's first documented id", got)
	}
}

func TestTheRowsPreferredModelWinsWhenTheServiceDoesNotContradictIt(t *testing.T) {
	source := Source{Preferred: "vendor-best"}
	for _, listed := range [][]string{nil, {"listed-first", "vendor-best"}} {
		if got := source.PreferredModel(Door{}, listed); got != "vendor-best" {
			t.Errorf("PreferredModel(%v) = %q, want the row preference", listed, got)
		}
	}
}

func TestAPreferredIdTheServiceDoesNotListFallsToTheFirstListed(t *testing.T) {
	source := Source{Preferred: "vendor-best"}
	if got := source.PreferredModel(Door{}, []string{"served-first", "served-second"}); got != "served-first" {
		t.Fatalf("preferred model = %q, want the service's first listed id", got)
	}
}

func TestAServiceWithoutAPreferredModelUsesItsFirstListedModel(t *testing.T) {
	if got := (Source{}).PreferredModel(Door{}, []string{"installed-first", "installed-second"}); got != "installed-first" {
		t.Fatalf("preferred model = %q, want the first installed id", got)
	}
}

func TestAServiceWithNothingListedAndNoPreferredMovesNothing(t *testing.T) {
	if got := (Source{}).PreferredModel(Door{}, nil); got != "" {
		t.Fatalf("an empty service invented %q", got)
	}
}

func TestAKeyPrefixOrdersDoorsAndNeverSkipsOne(t *testing.T) {
	source := Source{Doors: []Door{
		{ID: "metered", Metered: true},
		{ID: "plan", KeyPrefix: "sk-plan-"},
		{ID: "other"},
	}}
	got := source.OrderedDoors("sk-plan-example")
	if len(got) != 3 || got[0].ID != "plan" || got[1].ID != "metered" || got[2].ID != "other" {
		t.Fatalf("ordered doors = %+v", got)
	}
	if ordinary := source.OrderedDoors("another-shape"); len(ordinary) != 3 || ordinary[0].ID != "metered" {
		t.Fatalf("an unmatched key changed policy order: %+v", ordinary)
	}
}

func TestOnlyWireDistinctBillingProductsShipAsSeparateDoors(t *testing.T) {
	rows := Vendored()
	byID := make(map[string]Source, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	if minimax := byID["minimax"]; len(minimax.Doors) != 0 || minimax.Address == "" {
		t.Fatalf("MiniMax claims distinguishable billing doors without wire evidence: %+v", minimax.Doors)
	}
	for _, id := range []string{"moonshot", "qwen"} {
		source := byID[id]
		if len(source.Doors) != 2 {
			t.Fatalf("%s doors = %+v, want the documented plan and metered hosts", id, source.Doors)
		}
		if strings.TrimRight(source.Doors[0].Address, "/") == strings.TrimRight(source.Doors[1].Address, "/") {
			t.Fatalf("%s labels one wire as two billing products: %+v", id, source.Doors)
		}
		metered, ok := source.MeteredDoor()
		if !ok || metered.ID != source.Doors[1].ID {
			t.Fatalf("%s metered identity = %+v, found=%t", id, metered, ok)
		}
	}
}

func TestEveryVendoredProbeNamesTheSharedTimeout(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate modelsource.go")
	}
	file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(filepath.Dir(here), "modelsource.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var timeoutFields int
	ast.Inspect(file, func(node ast.Node) bool {
		field, ok := node.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		name, ok := field.Key.(*ast.Ident)
		if !ok || name.Name != "Timeout" {
			return true
		}
		timeoutFields++
		value, ok := field.Value.(*ast.Ident)
		if !ok || value.Name != "ProbeTimeout" {
			t.Errorf("a probe timeout does not use ProbeTimeout: %T", field.Value)
		}
		return true
	})
	if timeoutFields != 3 {
		t.Fatalf("modelsource describes %d probe timeout fields (models, chat, plan proof), want 3", timeoutFields)
	}
}

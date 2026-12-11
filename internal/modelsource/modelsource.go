// Package modelsource describes the places models come from without reading
// the machine or opening the network. Runtime facts are handed in by config.
package modelsource

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// ChatCompletionsPath is composed so the repository's model-send-path law
// continues to reserve the literal endpoint for internal/provider. This
// package only describes the path; internal/config performs the probe.
const ChatCompletionsPath = "/chat/" + "completions"

// DefaultID is the stable identity of the service an unqualified model uses.
// It is named once because persisted rows, qualification, and every surface
// must agree on which member of a Set is the compatibility default.
const DefaultID = "openrouter"

// CodexName is the Codex service's display name — its [Source.Name], the one
// every surface calls it by. It is named once because it is ALSO the endpoint
// a Codex call row names ([Source.ServedAs]): the ChatGPT backend names no
// server of its own, and the row reads `"endpoint":"Codex"` the way an
// OpenRouter row reads the upstream that served it (#1391).
const CodexName = "Codex"

// CustomID is the identity of the vendored custom service row. The FIRST
// custom connection a profile persists keeps this id, so profiles and tests
// written before custom connections could multiply stay byte-identical; later
// instances mint CustomID-<slug> ids and are told apart by IsCustomID.
const CustomID = "custom"

// IsCustomID reports whether a persisted row id names a custom connection:
// the vendored row itself, or one of the instances minted after it. One
// predicate because every surface that used to compare against the literal
// must treat the instances as the same KIND of service, never as a second
// vendor. It is case-insensitive the way Set.ByID is, because both read ids
// a person's profile holds.
func IsCustomID(id string) bool {
	id = strings.ToLower(strings.TrimSpace(id))
	return id == CustomID || strings.HasPrefix(id, CustomID+"-")
}

// IDWord turns a written connection name into the plain word a minted custom
// id carries: lowercase, every run of characters outside a-z and 0-9 one
// dash, edge dashes trimmed, and connection when nothing remains. Routing
// keys on the written name, so this is persistence vocabulary only.
func IDWord(written string) string {
	written = strings.ToLower(strings.TrimSpace(written))
	var out []rune
	for _, r := range written {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = append(out, r)
		case len(out) > 0 && out[len(out)-1] != '-':
			out = append(out, '-')
		}
	}
	word := strings.Trim(string(out), "-")
	if word == "" {
		return "connection"
	}
	return word
}

// ProbeTimeout is the watching-person ceiling shared by every vendored probe.
const ProbeTimeout = 10 * time.Second

// Listing is the vendored expectation for whether <base>/models exists on this
// service. It is a hint, never proof: connect always asks the service first,
// because silence in a documentation survey does not prove an endpoint absent.
type Listing int

const (
	// ListingNone is the first-try hint for a service no listing has been
	// observed on. It does NOT foreclose one: connect asks anyway, and a
	// service that answers is treated as a listing service from that moment.
	ListingNone Listing = iota
	// ListingModels is the first-try hint for a service whose model list is
	// documented or has been seen to answer.
	ListingModels
)

// Region is one of a vendor's separate hosts, which are separate accounts with
// separate keys.
type Region struct {
	ID      string
	Name    string
	Address string
}

// Door is one way of paying for the same vendor's models: a base URL, and the
// word a person reads for it. ORDER IS THE POLICY — the subsidised door is
// first, because a person who has paid a subscription meant to use it.
type Door struct {
	ID      string
	Name    string
	Address string
	// RegionAddresses overrides the door's address for specific regions.
	RegionAddresses map[string]string
	// Metered marks the road whose use can create a charge outside a fixed
	// plan. The fact lives on the door because an ID is persistence vocabulary,
	// not a billing policy for callers to reinterpret.
	Metered bool
	// KeyPrefix is a shortcut hint for ordering, never a claim. Every door is
	// still tried because a vendor may change its key convention.
	KeyPrefix string
	// Models is the catalog to trust when this door's own listing is wider than
	// the models the billing product actually serves. Empty believes the listing.
	Models []string
	// CheapModel is the door's default for small-work and reflex calls.
	CheapModel string
	// Observed says somebody has watched this door answer. It never gates use.
	Observed bool
}

// Probe is the cheap read that proves a key works. It is a description only;
// internal/config performs the request beside the key it needs.
type Probe struct {
	Address string
	Method  string
	Body    string
	Accepts []int
	Timeout time.Duration
}

// ReasoningDialect names the request field a service reads its thinking level
// from. It is a fact about the endpoint, declared on the row that describes it,
// because two endpoints serving the same model can read the same request
// differently: OpenRouter translates its unified `reasoning` object for every
// machine behind it, while DeepSeek's own API ignores that object and reads a
// top-level word of its own. Reading the address to tell them apart would be a
// guess, and this package does not guess (see [Source]).
type ReasoningDialect string

const (
	// ReasoningUnified is OpenRouter's `reasoning` object, an effort word or a
	// thinking budget. It is the zero value so every row that has not declared
	// otherwise keeps sending exactly the bytes it always sent.
	ReasoningUnified ReasoningDialect = ""

	// ReasoningEffortLowHighMax is a top-level `reasoning_effort` that takes
	// exactly the three words `low`, `high` and `max`. DeepSeek's first-party
	// API speaks it and advertises it per model on its listing
	// (`"effort":{"supported_levels":["low","high","max"]}`); it has no budget
	// form and no word between low and high.
	ReasoningEffortLowHighMax ReasoningDialect = "reasoning_effort:low,high,max"
)

// Source is one place models come from: an address, a key description, and the
// facts about what lives there. IT IS CONFIGURATION AND NEVER A GUESS — nothing
// here reads a hostname to decide anything, because a router is recognised by
// what it answers.
type Source struct {
	ID      string
	Written string
	Name    string
	Address string
	Doors   []Door
	Regions []Region
	KeyEnv  string
	// KeyShape validates a supplied key. Nil accepts any non-blank value;
	// KeyOptional is the only way a service accepts blank.
	KeyShape func(string) bool
	// KeyOptional is true only when this service explicitly accepts no key.
	// It is a fact about the service, never inferred from a validation function.
	KeyOptional bool
	// AddressOwned says the address is the person's to give: the service runs
	// wherever they run it, so a persisted row may carry an address of its own
	// and Address is only where it usually is. Ollama's is; a vendor's hosted
	// API never is, because there the address belongs to the vendor and moving
	// it would send the key somewhere the vendor is not.
	AddressOwned bool
	Probe        Probe
	Listing      Listing
	ProbeModel   string
	// PlanProof is the request that proves the key is covered by the plan this
	// row's one door names, for a service whose listing answers for any bearer
	// and so proves nothing about billing. A key it refuses is not saved: the
	// door would claim a subscription the key does not hold, and the calls would
	// bill whatever balance the account has instead.
	PlanProof Probe
	// KeyStartsWith is how the service's keys begin, for the sentence a wrong
	// paste is answered with. Empty means the OpenAI-shaped `sk-`.
	KeyStartsWith string
	// A ROW'S PREFERRED MUST BE ANSWERABLE ON EVERY DOOR IT CAN BIND. The door
	// is chosen by what the key proves, so this is the vendor's best model both
	// its subscription and metered roads serve, not simply its flagship.
	Preferred string
	// ServedAs is the endpoint a transcript's call row names for this service's
	// answers when an answer names no machine of its own; empty for every
	// service that has not declared one, whose silent answers name nothing.
	//
	// IT IS ATTRIBUTION FOR THE RECORD AND NOTHING ELSE. A name that arrived on
	// an ANSWER is evidence internal/provider learns from — a lane to rate, a
	// machine to pin, a router account to clear — and it is drawn beside the
	// model on the live screen. A service whose backend IS its one machine has
	// no lane to learn and no second machine to draw, so its name is declared
	// here and written only into the call row (internal/session's
	// [Agent.attributedEndpoint]), never put on the answer (#1391).
	ServedAs string
	// Reasoning is the dialect this service reads a thinking level in. Zero is
	// OpenRouter's unified object, which every router-shaped row speaks; a row
	// whose endpoint reads a field of its own declares it here, and the
	// provider adapter writes that field instead ([ReasoningDialect]).
	Reasoning ReasoningDialect
}

// Connected is one service with the two facts only a caller that may read the
// machine can fill in: the key that reaches it and the address it is at.
type Connected struct {
	Source  Source
	Key     string
	Address string
	// Home is the profile directory whose rotating credentials belong to this
	// connection. Empty keeps the ordinary codeaf state root.
	Home string
	// Door is the bound billing road. It is zero for a one-door service, so all
	// older status and runtime behaviour remains byte-identical.
	Door Door
	// Overflow is the metered road a bound plan may use only when the person has
	// explicitly chosen it. Nil means there is no such road.
	Overflow   *Door
	PlanPaused string
}

// HasCredentials reports whether the connection can authenticate, or explicitly
// accepts anonymous requests. A public catalog alone never connects an account.
func (c Connected) HasCredentials() bool {
	return strings.TrimSpace(c.Key) != "" || c.Source.KeyOptional
}

// Set is the services this profile talks to, in the person's own order, the
// default service first and always present.
type Set struct {
	services []Connected
}

// NewSet keeps services in the order given. The first service is the default.
func NewSet(services ...Connected) Set {
	return Set{services: append([]Connected(nil), services...)}
}

// Empty reports whether the set names no service at all.
func (s Set) Empty() bool { return len(s.services) == 0 }

// All returns a copy in the person's order, with the default first.
func (s Set) All() []Connected { return append([]Connected(nil), s.services...) }

// Default returns the first service, or the zero value for an empty set.
func (s Set) Default() Connected {
	if len(s.services) == 0 {
		return Connected{}
	}
	return s.services[0]
}

// Written returns every segment a connected service claims.
func (s Set) Written() []string {
	written := make([]string, 0, len(s.services))
	for _, service := range s.services {
		written = append(written, service.Source.Written)
	}
	return written
}

// ByID finds a service by its stable persisted identity.
func (s Set) ByID(id string) (Connected, bool) {
	id = strings.TrimSpace(id)
	for _, service := range s.services {
		if strings.EqualFold(strings.TrimSpace(service.Source.ID), id) {
			return service, true
		}
	}
	return Connected{}, false
}

// For answers the service that serves model and the bare model id to send.
// Thinking levels are removed by internal/config before this pure package is
// called because internal/roles reaches process state through os.
func (s Set) For(model string) (Connected, string) {
	if len(s.services) == 0 {
		return Connected{}, strings.TrimSpace(model)
	}
	segment, bare := Split(model, s.Written())
	if segment != "" {
		for _, service := range s.services {
			if strings.EqualFold(strings.TrimSpace(service.Source.Written), segment) {
				return service, bare
			}
		}
	}
	return s.services[0], strings.TrimSpace(model)
}

// CheapModelFor answers the selected connection's default for small work.
func (s Set) CheapModelFor(model string) string {
	prefix, _, qualified := strings.Cut(strings.TrimSpace(model), "/")
	if qualified && strings.TrimSpace(prefix) != "" {
		for _, service := range s.services {
			if strings.EqualFold(strings.TrimSpace(prefix), strings.TrimSpace(service.Source.Written)) {
				if service.HasCredentials() && service.Door.CheapModel != "" {
					return service.Qualify(service.Door.CheapModel)
				}
				break
			}
		}
	}
	return ""
}

// OrDefault makes a scalar account one default service. It preserves a set
// already supplied by a source-aware caller.
func (s Set) OrDefault(key, address string) Set {
	if !s.Empty() {
		return s
	}
	source := DefaultSource(address)
	return NewSet(Connected{Source: source, Key: key, Address: address})
}

// WithDefaultKey returns the same ordered set with its default member's key
// replaced. It is the live first-run handoff: callers may update the account
// without constructing a Connected value and duplicating source resolution.
func (s Set) WithDefaultKey(key string) Set {
	services := s.All()
	if len(services) == 0 {
		return s
	}
	services[0].Key = strings.TrimSpace(key)
	return NewSet(services...)
}

// DefaultSource is the synthesised OpenRouter row. The address is handed in
// because this package may not read the machine.
func DefaultSource(address string) Source {
	return Source{
		ID:       DefaultID,
		Written:  DefaultID,
		Name:     "OpenRouter",
		Address:  address,
		KeyEnv:   "OPENROUTER_API_KEY",
		KeyShape: LooksLikeAPIKey,
		Listing:  ListingModels,
		Probe:    listingProbe(),
	}
}

// AddressHost is the host a base URL is at, and the one step every caller
// takes before [SourceSlug]: the name a connection defaults to is the slug of
// its address's host. It lives beside SourceSlug because the two halves of
// that one rule were spelled three times — in the chat surface's draft, in
// config's mint, and inline in the surface's address step — and three copies
// of a defaulting rule drift into three different names for one host.
//
// AN ADDRESS THE SURFACE ALREADY VALIDATED IS THE NORMAL CASE; an unparseable
// one, or one with no host at all, falls back to the raw trimmed text, which
// is what lets a bare host typed with no scheme still answer a usable name
// (url.Parse reads mybox.local:9001 as a scheme and an opaque path, and its
// Hostname is empty).
func AddressHost(address string) string {
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(address)
	if err != nil || strings.TrimSpace(parsed.Hostname()) == "" {
		return address
	}
	return parsed.Hostname()
}

// SourceSlug turns a base URL's host into the short word a person reads for
// the connection: api.deepseek.com answers deepseek, mybox.local answers
// mybox. It moved here from the chat surface so config and both surfaces
// derive one name from one host. AN ADDRESS THAT IS AN IP LITERAL IS TAKEN
// WHOLE: 127.0.0.1 answers 127-0-0-1, not the 0 the old derivation read off
// its last dot-separated label, and an IPv6 literal keeps its groups in order
// (::1 answers ipv6-1, fe80::1 answers fe80-1) — brackets are stripped
// defensively, a zone id is cut first (fe80::1%eth0 answers fe80-1, because
// the zone names the interface and not the host), :: and runs of mapped
// dashes collapse to one, and a colon-host that reduces to digits alone
// carries the ipv6- prefix so ::1 does not read as "1"; a hex group like
// fe80 keeps no prefix, because hex digits a-f are letters. A host that yields nothing answers CustomID, which is what the
// surface it moved from answered and keeps that path byte-identical.
func SourceSlug(host string) string {
	raw := strings.ToLower(strings.TrimSpace(host))
	if ipLiteral(raw) {
		raw, _, _ = strings.Cut(raw, "%")
		word := strings.Trim(strings.Join(strings.FieldsFunc(raw, func(r rune) bool {
			return r == '.' || r == ':'
		}), "-"), "[]-")
		// A literal that reduces to nothing — a bare "::" — has no host word
		// to read and answers what a blank host answers.
		if word == "" {
			return CustomID
		}
		noLetter := true
		for _, r := range word {
			if (r >= 'a' && r <= 'z') || r == '-' {
				noLetter = false
				break
			}
		}
		if noLetter && strings.Contains(raw, ":") {
			return "ipv6-" + word
		}
		return word
	}
	host = raw
	parts := strings.Split(host, ".")
	if len(parts) > 2 {
		parts = parts[:len(parts)-1]
		host = parts[len(parts)-1]
	} else if len(parts) > 0 {
		host = parts[0]
	}
	var out []rune
	for _, r := range host {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = append(out, r)
		case len(out) > 0 && out[len(out)-1] != '-':
			out = append(out, '-')
		}
	}
	word := strings.Trim(string(out), "-")
	if word == "" {
		return CustomID
	}
	return word
}

// ipLiteral reports whether host is an IP address written out in full,
// judged the way net.ParseIP would, using string work only because this
// package may not import net. An IPv6 literal carries a colon, which no
// hostname may; an IPv4 literal is four decimal labels, each 0-255, none
// with a leading zero.
func ipLiteral(host string) bool {
	if strings.Contains(host, ":") {
		return true
	}
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	for _, part := range parts {
		if part == "" || len(part) > 3 {
			return false
		}
		if len(part) > 1 && part[0] == '0' {
			return false
		}
		value := 0
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return false
			}
			value = value*10 + int(part[i]-'0')
		}
		if value > 255 {
			return false
		}
	}
	return true
}

// Split applies the service-prefix grammar to an already level-less model id.
// A first segment that is not a connected Written remains part of the default
// service's model id.
func Split(model string, written []string) (segment, bare string) {
	model = strings.TrimSpace(model)
	slash := strings.Index(model, "/")
	if slash <= 0 {
		return "", model
	}
	candidate := strings.TrimSpace(model[:slash])
	for _, name := range written {
		if strings.EqualFold(candidate, strings.TrimSpace(name)) {
			return candidate, strings.TrimSpace(model[slash+1:])
		}
	}
	return "", model
}

// Qualify spells a model the way a person selects it. Default-service and
// unnamed rows remain unqualified for compatibility.
func (c Connected) Qualify(bare string) string {
	written := strings.TrimSpace(c.Source.Written)
	if written == "" || strings.EqualFold(strings.TrimSpace(c.Source.ID), DefaultID) {
		return strings.TrimSpace(bare)
	}
	return written + "/" + strings.TrimSpace(bare)
}

// LooksLikeAPIKey is the shared OpenAI-shaped key rule. Config delegates its
// first-run check here so the DeepSeek row and the default service cannot drift.
func LooksLikeAPIKey(key string) bool {
	key = strings.TrimSpace(key)
	return strings.HasPrefix(key, "sk-") && len(key) >= 20 && !strings.ContainsAny(key, " \t\r\n")
}

// LooksLikeOpenCodeKey is the Go subscription's key rule. Its keys carry an
// oc_sk_ prefix, which the OpenAI-shaped rule refuses before any request.
func LooksLikeOpenCodeKey(key string) bool {
	key = strings.TrimSpace(key)
	return strings.HasPrefix(key, "oc_sk_") && len(key) > len("oc_sk_") && !strings.ContainsAny(key, " \t\r\n")
}

const (
	zaiPreferredModel      = "glm-5.4"
	zaiFlashModel          = "glm-5.3-flash"
	moonshotPreferredModel = "kimi-k2.7-code"
	minimaxPreferredModel  = "MiniMax-M3"
	opencodeGoAddress      = "https://opencode.ai/inference/go/v1"
	opencodeGoPreferred    = "glm-5.3"
)

// Vendored returns the service descriptions shipped by this phase.
func Vendored() []Source {
	return []Source{
		{
			ID: "deepseek", Written: "deepseek", Name: "DeepSeek",
			Address: "https://api.deepseek.com/v1", KeyEnv: "DEEPSEEK_API_KEY",
			KeyShape: LooksLikeAPIKey, Listing: ListingModels, Probe: listingProbe(),
			Preferred: "deepseek-v4-pro",
			// OBSERVED 2026-11-22: api.deepseek.com ignores OpenRouter's
			// `reasoning` object, so every level ran at DeepSeek's default and
			// max was unreachable. Its listing names the field it does read.
			Reasoning: ReasoningEffortLowHighMax,
		},
		{
			ID: "z-ai", Written: "z-ai", Name: "Z.ai", KeyEnv: "ZHIPU_API_KEY",
			Doors: []Door{
				{
					ID: "coding-plan", Name: "coding plan", Address: "https://api.z.ai/api/coding/paas/v4",
					RegionAddresses: map[string]string{"cn": "https://open.bigmodel.cn/api/coding/paas/v4"},
					Models:          []string{zaiPreferredModel, zaiFlashModel, "glm-5.3"},
					CheapModel:      zaiFlashModel,
					Observed:        true,
				},
				{ID: "metered", Name: "pay-as-you-go", Address: "https://api.z.ai/api/paas/v4", Metered: true, Observed: true},
			},
			Regions: []Region{
				{ID: "intl", Name: "International", Address: "https://api.z.ai/api/paas/v4"},
				{ID: "cn", Name: "China", Address: "https://open.bigmodel.cn/api/paas/v4"},
			},
			// OBSERVED, NOT SURVEYED. B-provider-landscape.md records Z.ai's
			// /models as undocumented; a live run against api.z.ai answered 200
			// with ten models. The survey's silence was read as absence once and
			// it cost a valid key its connection, so this row says what the
			// endpoint actually does. The fallback model stays for the regions
			// or the day it stops.
			Listing: ListingModels, ProbeModel: zaiFlashModel, Probe: listingProbe(),
			Preferred: zaiPreferredModel,
		},
		{
			ID: "moonshot", Written: "moonshot", Name: "Moonshot", KeyEnv: "MOONSHOT_API_KEY",
			Doors: []Door{
				{ID: "kimi-code", Name: "kimi code", Address: "https://api.kimi.com/coding/v1"},
				{ID: "metered", Name: "pay-as-you-go", Address: "https://api.moonshot.ai/v1", Metered: true},
			},
			Regions: []Region{
				{ID: "intl", Name: "International", Address: "https://api.moonshot.ai/v1"},
				{ID: "cn", Name: "China", Address: "https://api.moonshot.cn/v1"},
			},
			Listing: ListingNone, ProbeModel: moonshotPreferredModel, Probe: listingProbe(),
			Preferred: moonshotPreferredModel,
		},
		{
			ID: "minimax", Written: "minimax", Name: "MiniMax", KeyEnv: "MINIMAX_API_KEY",
			Address: "https://api.minimax.io/v1", KeyShape: LooksLikeAPIKey,
			// MiniMax's plan and metered calls currently have no wire-level
			// distinction: the same host, bearer, model and request can spend either
			// balance. Two doors return only when an observed response field, header
			// or error can prove which billing product answered.
			Listing: ListingNone, ProbeModel: minimaxPreferredModel, Probe: listingProbe(),
			Preferred: minimaxPreferredModel,
		},
		{
			ID: "qwen", Written: "qwen", Name: "Alibaba Qwen", KeyEnv: "DASHSCOPE_API_KEY",
			Doors: []Door{
				{ID: "coding-plan", Name: "coding plan", Address: "https://coding-intl.dashscope.aliyuncs.com/v1", KeyPrefix: "sk-sp-"},
				{ID: "metered", Name: "pay-as-you-go", Address: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", Metered: true},
			},
			Regions: []Region{
				{ID: "intl", Name: "International", Address: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"},
				{ID: "cn", Name: "China", Address: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
			},
			Listing: ListingNone, ProbeModel: "qwen3.8-flash", Probe: listingProbe(),
			Preferred: "qwen3.7-plus",
		},
		{
			// OBSERVED 2026-10-02 against api.aiand.com: one door, and
			// <base>/models answering 200 with thirteen models under the
			// catalog's own vendor/model spelling. Nothing on the wire tells a
			// plan from metered credit — the same host, bearer, model and
			// request spend the balance either way — so this row claims NO
			// second door, the way MiniMax's does not, and returns one only
			// when an observed response field, header or error can prove which
			// billing product answered. It serves Japan only, so there are no
			// regions. Its backend is vLLM over several kinds of GPU rather
			// than one named machine, so nothing about an answer names a
			// server and there is no ServedAs either.
			ID: "aiand", Written: "aiand", Name: "ai&", KeyEnv: "AIAND_API_KEY",
			Address: "https://api.aiand.com/v1", KeyShape: LooksLikeAPIKey,
			// The probe model is the cheapest lane that still holds a million
			// tokens of context ($0.15/$0.25 as listed), and the preference is
			// the cheapest lane that also takes a FILE — the rule [Source] states
			// is "the vendor's best model, not simply its flagship", and a model
			// that refuses an attachment cannot be the best one a person lands
			// on.
			//
			// READ 2026-10-02 off the vendor's own manifest, which is where these
			// two figures come from: `zai-org/glm-5.3` takes
			// text alone — `attachment: false`, `input: [text]` — so a person who
			// dropped a screenshot into their first ai& conversation was refused by
			// the model codeaf had just seated them on. `zai-org/glm-5.3-flash` is
			// the same family and the same million tokens (1048550 against
			// 1048576), takes text, image and video, and costs $0.15/$0.50 against
			// the flagship's $1.00/$4.00. Four of the thirteen rows take
			// attachments; this is the cheapest of the four that also holds 1M, so
			// it is the preference rather than the flagship.
			Listing: ListingModels, ProbeModel: "deepseek-ai/deepseek-v4-flash",
			Probe: listingProbe(), Preferred: "zai-org/glm-5.3-flash",
		},
		{
			ID: "codex", Written: "codex", Name: CodexName, ServedAs: CodexName,
			Address:  "https://chatgpt.com/backend-api/codex",
			KeyShape: func(key string) bool { return strings.TrimSpace(key) == "chatgpt" },
			Listing:  ListingNone, Probe: Probe{}, Preferred: "gpt-5.5",
		},
		{
			ID: "ollama", Written: "ollama", Name: "Ollama",
			Address: "http://localhost:11434/v1", KeyOptional: true, AddressOwned: true,
			Listing: ListingModels, Probe: listingProbe(), Preferred: "",
		},
		{
			ID: CustomID, Written: CustomID, Name: "Custom OpenAI-compatible API",
			Listing: ListingModels, Probe: listingProbe(), Preferred: "",
		},
		{
			// CLAUDE CODE IS THE PERSON'S OWN PROGRAM, SIGNED IN ON THEIR OWN
			// ACCOUNT. Nothing is dialled at this address: the service's
			// transport (internal/claudemodel) answers every request by running
			// the installed Claude Code, and its key is only a sentinel that
			// says it is signed in.
			ID: "claude-code", Written: "claude-code", Name: "Claude Code", ServedAs: "Claude Code",
			Address:  "http://claude-code.local/v1",
			KeyShape: func(key string) bool { return strings.TrimSpace(key) == "claude-code" },
			Listing:  ListingNone, Probe: Probe{}, Preferred: "sonnet",
		},
		{
			// The Go plan has one endpoint and one door. Its /models answers
			// for any bearer, so the door is proved by the usage meter instead:
			// GET /usage answers 200 for a key a Go subscription covers and 403
			// "Go subscription required" for one it does not, whose
			// calls would draw from the workspace balance. Extra Usage, an
			// opt-in on the service's console, can still spend credits past a
			// spent window on this same endpoint; nothing on the wire says so.
			ID: "opencode-go", Written: "opencode-go", Name: "OpenCode Go",
			Address: opencodeGoAddress, KeyEnv: "OPENCODE_API_KEY", KeyShape: LooksLikeOpenCodeKey,
			KeyStartsWith: "oc_sk_",
			Doors:         []Door{{ID: "go", Name: "Go", Address: opencodeGoAddress}},
			Listing:       ListingModels, Probe: listingProbe(), Preferred: opencodeGoPreferred,
			PlanProof: Probe{Address: "/usage", Method: "GET", Accepts: []int{200}, Timeout: ProbeTimeout},
		},
		{
			// OBSERVED 2026-12-08 against api.aimlapi.com: one OpenAI-compatible
			// door at <base>/chat/completions, and <base>/models answering 200
			// under <vendor>/<model> ids. Like ai& it is itself a router, so a
			// send keeps the listed id whole. Usage is pay-as-you-go from one
			// balance, so there is no second door and no region. Its keys are
			// not sk- shaped, so the row takes any non-blank key and lets the
			// listing probe decide.
			ID: "aimlapi", Written: "aimlapi", Name: "AI/ML API", KeyEnv: "AIMLAPI_API_KEY",
			Address: "https://api.aimlapi.com/v1",
			// READ 2026-12-08 off https://api.aimlapi.com/v1/models?include=all,
			// rows of type openai/chat-completions. The probe is the cheapest row
			// that lists tools, vision and streaming ($0.0675/$0.27 per million);
			// the preference is google/gemini-3.8-flash, which lists the same
			// three plus parallel tool calls and a 1048576-token context at
			// $0.75/$3.75.
			Listing: ListingModels, ProbeModel: "deepseek/deepseek-v4.1-flash",
			Probe: listingProbe(), Preferred: "google/gemini-3.8-flash",
		},
	}
}

// PreferredModel answers the model a newly connected service should put the
// conversation on. THE ORDER IS THE POLICY: a door's documented catalog is
// narrower than the vendor row, then a row preference is trusted only when the
// service did not list models or listed that id, and only then may the first
// listed id stand in. Empty means there is no honest move to make.
func (s Source) PreferredModel(door Door, listed []string) string {
	if len(door.Models) > 0 {
		return strings.TrimSpace(door.Models[0])
	}
	preferred := strings.TrimSpace(s.Preferred)
	if preferred != "" {
		if len(listed) == 0 {
			return preferred
		}
		for _, id := range listed {
			if strings.TrimSpace(id) == preferred {
				return preferred
			}
		}
	}
	for _, id := range listed {
		if id = strings.TrimSpace(id); id != "" {
			return id
		}
	}
	return ""
}

// MeteredDoor returns the one separately billed road described by this
// service. A missing answer means the service has no honest overflow road.
func (s Source) MeteredDoor() (Door, bool) {
	for _, door := range s.Doors {
		if door.Metered {
			return door, true
		}
	}
	return Door{}, false
}

// OrderedDoors returns every billing road exactly once. A matching prefix moves
// its likely door to the front and never removes any alternative.
func (s Source) OrderedDoors(key string) []Door {
	doors := append([]Door(nil), s.Doors...)
	key = strings.TrimSpace(key)
	for index, door := range doors {
		if door.KeyPrefix != "" && strings.HasPrefix(key, door.KeyPrefix) {
			copy(doors[1:index+1], doors[0:index])
			doors[0] = door
			break
		}
	}
	return doors
}

func listingProbe() Probe {
	return Probe{Address: "/models", Method: "GET", Accepts: []int{200}, Timeout: ProbeTimeout}
}

func completionProbe(model string) Probe {
	return Probe{
		Address: ChatCompletionsPath, Method: "POST", Timeout: ProbeTimeout,
		Accepts: []int{200},
		Body:    fmt.Sprintf(`{"model":%q,"max_tokens":1,"messages":[{"role":"user","content":"hi"}]}`, model),
	}
}

// FallbackProbe describes the one-token check used only after /models proves
// absent. An empty ProbeModel deliberately means believe the key until its first
// real call; guessing a current billable model is worse than deferring proof.
func (s Source) FallbackProbe() Probe {
	if strings.TrimSpace(s.ProbeModel) == "" {
		return Probe{}
	}
	return completionProbe(s.ProbeModel)
}

// DoorProbe is the one-token request that proves which billing road this key
// can use. A multi-door row must name a current model rather than guess at the
// call site.
func (s Source) DoorProbe() Probe {
	if strings.TrimSpace(s.ProbeModel) == "" {
		return Probe{}
	}
	return completionProbe(s.ProbeModel)
}

// Collision says why a proposed Written may not be used, and what to use
// instead. Author segments arrive as an argument because this package may not
// reach internal/catalog.
func Collides(written string, taken []string, authors []string) (suggestion string, collides bool) {
	written = strings.TrimSpace(written)
	occupied := make(map[string]bool, len(taken)+len(authors))
	for _, value := range append(append([]string(nil), taken...), authors...) {
		occupied[strings.ToLower(strings.TrimSpace(value))] = true
	}
	if !occupied[strings.ToLower(written)] {
		return "", false
	}
	base := written + "-direct"
	if !occupied[strings.ToLower(base)] {
		return base, true
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if !occupied[strings.ToLower(candidate)] {
			return candidate, true
		}
	}
}

// OutcomeKind distinguishes the facts learned by a connect attempt.
type OutcomeKind int

const (
	OutcomeConnected OutcomeKind = iota
	OutcomeRefused
	OutcomeAccountCannotPay
	OutcomeUnanswered
	OutcomeWrongShape
)

// Outcome is what a connect attempt learned, in facts rather than a sentence:
// the surface owns the words and this package owns the truth.
type Outcome struct {
	Kind       OutcomeKind
	VendorSaid string
	// Status is the service's own status code on a refusal, when it answered
	// one; zero when it did not, or when the outcome is not a refusal.
	Status int
	Models int
	// ModelIDs are the non-empty ids carried by an answered listing. Keeping
	// them lets the surface retain the list it already paid for instead of
	// making a second catalog-shaped response the only road to the picker.
	ModelIDs []string
	Listed   bool
	// Refreshed distinguishes an answered live list from the vendored fallback.
	// It is meaningful only when Listed is true.
	Refreshed bool
	Door      Door
	// KeyStartsWith is carried on a wrong-shape outcome: how the service's keys
	// begin, when it is not the OpenAI-shaped `sk-`.
	KeyStartsWith string
	// PlanPaused records that the selected door proved the plan exists but its
	// current usage window is spent. PlanReset is the vendor's readable reset
	// time when it supplied one, and Overflow is the separately billed road the
	// person may explicitly choose later.
	PlanPaused bool
	PlanReset  string
	Overflow   *Door
}

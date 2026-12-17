// Package googleroute identifies model routes that may receive Google data.
package googleroute

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/modelsource"
)

const (
	ToolRefusal = "Gmail and Calendar only work with Claude, GPT or Gemini models through OpenRouter, or a model on your own computer, so your Google data never reaches a provider that may train on it. Switch models to use them."
	ChatRefusal = "This chat contains Gmail or Calendar content, so it can only continue with a Claude, GPT or Gemini model through OpenRouter, or a model on your own computer."
	AfiIdle     = "Afi is paused: its model is not a Claude, GPT or Gemini model through OpenRouter, or a model on your own computer, so your Gmail and Calendar never leave for a provider that may train on them."
)

// These families' ZDR endpoints on OpenRouter are first-party clouds only:
// Claude on Amazon Bedrock or Google Vertex, GPT on OpenAI or Azure, and
// Gemini on Google.
var openRouterAllowedFamilies = []struct {
	vendor  string
	prefix  string
	exclude []string
}{
	{vendor: "anthropic", prefix: "claude-"},
	{vendor: "openai", prefix: "gpt-", exclude: []string{"gpt-oss"}},
	{vendor: "google", prefix: "gemini-"},
}

// Safe judges the resolved service and its address without looking up hostnames.
func Safe(route modelsource.Connected) bool {
	return SafeAddress(route.Source.ID, route.Address)
}

// SafeModel judges both the resolved service and the model sent to it.
// Local routes accept any model; openrouter.ai routes accept only the
// allowlisted first-party ZDR families.
func SafeModel(route modelsource.Connected, model string) bool {
	return SafeAddressModel(route.Source.ID, route.Address, model)
}

// SafeAddress is Safe for a caller that holds a source id and an address
// separately, such as a built client or a plan's overflow road, and so has no
// resolved service to hand over.
func SafeAddress(sourceID, rawAddress string) bool {
	return safeRoute(sourceID, rawAddress, "", false)
}

// SafeAddressModel is SafeModel for a caller that holds a source id, address
// and model separately.
func SafeAddressModel(sourceID, rawAddress, model string) bool {
	return safeRoute(sourceID, rawAddress, model, true)
}

func safeRoute(sourceID, rawAddress, model string, checkModel bool) bool {
	address, err := url.Parse(strings.TrimSpace(rawAddress))
	if err != nil || address.Hostname() == "" || (address.Scheme != "https" && address.Scheme != "http") {
		return false
	}
	host := strings.ToLower(address.Hostname())
	id := strings.ToLower(strings.TrimSpace(sourceID))
	switch {
	case id == modelsource.DefaultID:
		if localHost(host) {
			return true
		}
		// OpenRouter's request policy checks the host without stripping a trailing dot.
		if !inDomain(host, "openrouter.ai") {
			return false
		}
		return !checkModel || allowedOpenRouterModel(model)
	case id == "ollama":
		return !inDomain(strings.TrimSuffix(host, "."), "ollama.com")
	case modelsource.IsCustomID(id):
		return localHost(host)
	default:
		return false
	}
}

func allowedOpenRouterModel(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	id = strings.TrimPrefix(id, "~")
	if base, _, ok := strings.Cut(id, ":"); ok {
		id = base
	}
	vendor, name, ok := strings.Cut(id, "/")
	if !ok {
		return false
	}
	for _, family := range openRouterAllowedFamilies {
		if vendor != family.vendor || !strings.HasPrefix(name, family.prefix) {
			continue
		}
		for _, excluded := range family.exclude {
			if strings.HasPrefix(name, excluded) {
				return false
			}
		}
		return len(name) > len(family.prefix)
	}
	return false
}

func inDomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func localHost(host string) bool {
	if host == "localhost" || host == "localhost." {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate()
}

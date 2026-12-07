// Package googleroute identifies model routes that may receive Google data.
package googleroute

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/modelsource"
)

const (
	ToolRefusal = "Gmail and Calendar only work with OpenRouter or a model on your own computer, so your Google data never reaches a provider that may train on it. Switch models to use them."
	ChatRefusal = "This chat contains Gmail or Calendar content, so it can only continue with OpenRouter or a local model."
	AfiIdle     = "Afi is paused: its model route is not OpenRouter or a model on your own computer, so your Gmail and Calendar never leave for a provider that may train on them."
)

// Safe judges the resolved service and its address without looking up hostnames.
func Safe(route modelsource.Connected) bool {
	return SafeAddress(route.Source.ID, route.Address)
}

// SafeAddress is Safe for a caller that holds a source id and an address
// separately, such as a built client or a plan's overflow road, and so has no
// resolved service to hand over.
func SafeAddress(sourceID, rawAddress string) bool {
	address, err := url.Parse(strings.TrimSpace(rawAddress))
	if err != nil || address.Hostname() == "" || (address.Scheme != "https" && address.Scheme != "http") {
		return false
	}
	host := strings.ToLower(address.Hostname())
	id := strings.ToLower(strings.TrimSpace(sourceID))
	switch {
	case id == modelsource.DefaultID:
		// OpenRouter's request policy checks the host without stripping a trailing dot.
		return inDomain(host, "openrouter.ai") || localHost(host)
	case id == "ollama":
		return !inDomain(strings.TrimSuffix(host, "."), "ollama.com")
	case modelsource.IsCustomID(id):
		return localHost(host)
	default:
		return false
	}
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

// Package googleroute identifies model routes that may receive Google data.
package googleroute

import (
	"net/netip"
	"net/url"
	"strings"

	"github.com/Agent-Field/codeaf/internal/modelsource"
)

const (
	ToolRefusal = "Gmail and Calendar only work through OpenRouter with zero data retention, or with a model on your own computer. Switch models to use them."
	ChatRefusal = "This chat contains Gmail or Calendar content, so it can only continue through OpenRouter with zero data retention, or with a model on your own computer."
	AfiIdle     = "Afi is paused: its model is not on OpenRouter or on your own computer, so your Gmail and Calendar never leave for a provider that may keep or train on them."
)

// Safe judges the resolved service and its address without looking up hostnames.
func Safe(route modelsource.Connected) bool {
	return SafeAddress(route.Source.ID, route.Address)
}

// SafeModel judges the resolved service and model for Google data.
// Local routes and openrouter.ai routes accept any model: on openrouter.ai,
// zero data retention (provider.zdr = true and provider.data_collection = "deny")
// is enforced at send time in internal/provider and fails closed if it cannot be set.
func SafeModel(route modelsource.Connected, model string) bool {
	return SafeAddressModel(route.Source.ID, route.Address, model)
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
		if localHost(host) {
			return true
		}
		// OpenRouter's request policy checks the host without stripping a trailing dot.
		return inDomain(host, "openrouter.ai")
	case id == "ollama":
		return !inDomain(strings.TrimSuffix(host, "."), "ollama.com")
	case modelsource.IsCustomID(id):
		return localHost(host)
	default:
		return false
	}
}

// SafeAddressModel is SafeModel for a caller that holds a source id, address
// and model separately. Any model is allowed on openrouter.ai because zero data
// retention is enforced on the request body at send time.
func SafeAddressModel(sourceID, rawAddress, _ string) bool {
	return SafeAddress(sourceID, rawAddress)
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

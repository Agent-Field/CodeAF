package config

import (
	"slices"
	"strings"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/crewroute"
	"github.com/Agent-Field/codeaf/internal/modelsource"
	"github.com/Agent-Field/codeaf/internal/roles"
)

type modelTagMode uint8

const (
	modelTagRead modelTagMode = iota
	modelTagWrite
)

// ValidateTierValueAt validates a tier choice against this profile's remembered
// local models when the pure tier gate would read the tag as a mistyped level.
func ValidateTierValueAt(profileDir, value string) error {
	err := ValidateTierValue(value)
	if err != nil && acceptsLocalModelTag(profileDir, CrewProvidersAt(profileDir), strings.TrimSpace(value), "", modelTagWrite, nil) {
		return nil
	}
	return err
}

// ParseCrewPinAt reads a new pin, where a local tag must be one the connection
// actually listed. Saved pins use read mode so a cold listing does not unpin them.
func ParseCrewPinAt(profileDir, raw string) (CrewPin, bool, error) {
	return parseCrewPinAt(profileDir, raw, modelTagWrite)
}

func parseCrewPinAt(profileDir, raw string, mode modelTagMode) (CrewPin, bool, error) {
	pin, auto, err := ParseCrewPin(raw)
	if err == nil {
		return pin, auto, nil
	}
	model, provider := strings.TrimSpace(raw), ""
	if at := strings.LastIndex(model, "@"); at > 0 {
		model, provider = strings.TrimSpace(model[:at]), strings.ToLower(strings.TrimSpace(model[at+1:]))
		if provider == "" {
			return pin, auto, err
		}
	}
	if acceptsLocalModelTag(profileDir, CrewProvidersAt(profileDir), model, provider, mode, nil) {
		return CrewPin{Model: model, Provider: provider}, false, nil
	}
	return pin, auto, err
}

// acceptsLocalModelTag checks the provider-qualified spelling before consulting
// the listing. This keeps a catalog route or a typo from becoming a model ID.
func acceptsLocalModelTag(profileDir string, providers []CrewProvider, id, provider string, mode modelTagMode, served func(string, string) (string, bool)) bool {
	local, bare, ok := localModelTag(id, providers)
	if !ok {
		return false
	}
	if provider != "" {
		if named, connected := crewProviderByID(providers, provider); connected {
			provider = named.ID
		}
		if provider != local.ID {
			return false
		}
	}
	if mode == modelTagRead {
		return true
	}
	sources := ResolveSources(profileDir, APIKeyAt(profileDir), DefaultBaseURL)
	service, ok := sources.ByID(local.ID)
	if !ok || !strings.EqualFold(service.Source.Written, local.Written) {
		return false
	}
	for _, model := range recallCached(CatalogOptionsFor(service, profileDir)) {
		if model.ID == bare {
			return true
		}
	}
	if served != nil {
		// The picker groups local models by the connection's written name.
		listed, ok := served(id, strings.ToLower(local.Written))
		return ok && listed == id
	}
	return false
}

// localModelTag identifies the same tag for acceptance and routing so reserved
// suffixes and IDs with thinking levels keep their catalog behavior.
func localModelTag(id string, providers []CrewProvider) (CrewProvider, string, bool) {
	prefix, bare, qualified := strings.Cut(id, "/")
	if !qualified {
		return CrewProvider{}, "", false
	}
	colon := strings.LastIndex(bare, ":")
	if colon <= strings.LastIndex(bare, "/")+1 {
		return CrewProvider{}, "", false
	}
	_, level := roles.SplitEffort(id)
	suffix := strings.ToLower(strings.TrimSpace(bare[colon+1:]))
	if level != "" || suffix == "" || suffix == "nitro" || suffix == "floor" || levelLikeTag(suffix) || crewroute.IsFree(id) {
		return CrewProvider{}, "", false
	}
	// The saved rows use delimiters that would split some IDs on readback.
	for _, r := range id {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-/:+", r) {
			return CrewProvider{}, "", false
		}
	}
	if owner, connected := crewProviderOwningPrefix(providers, prefix); connected {
		return owner, bare, owner.Kind == crewroute.Local
	}
	// Keep a saved tag recognizable after its default connection is removed.
	for _, source := range modelsource.Vendored() {
		if source.ID == "ollama" && strings.EqualFold(source.Written, prefix) {
			return CrewProvider{ID: source.ID, Name: source.Name, Written: source.Written, Kind: crewroute.Local}, bare, true
		}
	}
	return CrewProvider{}, "", false
}

// crewProviderOwningPrefix follows the wire router's first-owner rule so a
// later local connection cannot claim a prefix already used by another source.
func crewProviderOwningPrefix(providers []CrewProvider, prefix string) (CrewProvider, bool) {
	for _, provider := range providers {
		if strings.EqualFold(provider.Written, prefix) {
			return provider, true
		}
	}
	return CrewProvider{}, false
}

func levelLikeTag(suffix string) bool {
	switch suffix {
	case "off", "of", "max", "none", "xhigh", "mid", "med", "minimal", "ultra", "auto":
		return true
	}
	tag := []rune(suffix)
	for _, level := range roles.Efforts {
		if oneTagEditAway(tag, []rune(level)) {
			return true
		}
	}
	return false
}

// oneTagEditAway covers a missing, extra, substituted or swapped character
// because those spellings are more likely to be a mistyped level than a tag.
func oneTagEditAway(a, b []rune) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	first := 0
	for first < len(a) && a[first] == b[first] {
		first++
	}
	if first == len(a) {
		return true
	}
	switch {
	case len(a) < len(b):
		return slices.Equal(a[first:], b[first+1:])
	case slices.Equal(a[first+1:], b[first+1:]):
		return true
	default:
		next := first + 1
		return next < len(a) && a[first] == b[next] && a[next] == b[first] &&
			slices.Equal(a[next+1:], b[next+1:])
	}
}

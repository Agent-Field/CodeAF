package modelsource

import "strings"

// OllamaID is the stable source identity, independent of the connection name.
const OllamaID = "ollama"

const ollamaLatestTag = ":latest"

// ListedID gives Ollama's default tag its bare spelling because tier rows
// reserve the colon suffix for a thinking level.
func ListedID(source, id string) string {
	if strings.EqualFold(source, OllamaID) && id != ollamaLatestTag {
		return strings.TrimSuffix(id, ollamaLatestTag)
	}
	return id
}

// MatchesLegacyLatest recognizes a saved Ollama tag after exact matches have
// been checked, so a row still listed under the saved spelling wins.
func MatchesLegacyLatest(source, saved, listed string) bool {
	bare := ListedID(source, saved)
	return bare != saved && strings.EqualFold(bare, listed)
}

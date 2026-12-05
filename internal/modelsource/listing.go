package modelsource

import "strings"

// OllamaID is the stable source identity, independent of the connection name.
const OllamaID = "ollama"

const ollamaLatestTag = ":latest"

// ListedID gives Ollama's default tag its bare spelling because tier rows
// reserve the colon suffix for a thinking level. Only the source `ollama` is
// touched, only the exact lowercase `:latest` at the end goes, and an id that
// would become empty stays as it is.
//
// THE RULE IS STABLE UNDER REPEATING. A listing is cleaned once where it is
// read off the wire and again where each cache is read back, so a rule that
// stripped one tag per pass would give a different answer on each pass. An
// Ollama tag cannot itself contain a colon, so an id ending `:latest:latest`
// is not a name a server can list; it loses both and every pass agrees.
func ListedID(source, id string) string {
	if !strings.EqualFold(source, OllamaID) {
		return id
	}
	for id != ollamaLatestTag && strings.HasSuffix(id, ollamaLatestTag) {
		id = strings.TrimSuffix(id, ollamaLatestTag)
	}
	return id
}

// MatchesLegacyLatest recognizes a saved Ollama tag after exact matches have
// been checked, so a row still listed under the saved spelling wins.
func MatchesLegacyLatest(source, saved, listed string) bool {
	bare := ListedID(source, saved)
	return bare != saved && strings.EqualFold(bare, listed)
}

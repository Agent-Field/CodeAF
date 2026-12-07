package knowledge

import (
	"os"
	"path/filepath"
	"strings"
)

// collectionName derives a display title for learned collections, including
// existing ones. The original workspace stays the collection key.
func collectionName(workspace string) string {
	value := strings.TrimSpace(workspace)
	if value == "" || !(strings.HasPrefix(value, "/") || strings.HasPrefix(value, `\\`) ||
		(len(value) >= 3 && value[1] == ':' && (value[2] == '/' || value[2] == '\\'))) {
		return value
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == filepath.Clean(value) {
		return "~"
	}
	value = strings.TrimRight(value, `/\`)
	if i := strings.LastIndexAny(value, `/\`); i >= 0 {
		value = value[i+1:]
	}
	if value == "" || value == "." || value == ".." || (len(value) == 2 && value[1] == ':') {
		return "Root"
	}
	return value
}

package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"

	"github.com/Agent-Field/codeaf/internal/provider"
)

// journalThinkingTokens sums the thinking tokens every ended model call on a
// task's journal reported ([journalFlight.Reasoning]). The journal keeps the
// counts; this reads them back, so nothing is kept twice. An unreadable
// journal is zero.
func journalThinkingTokens(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	total := 0
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 8<<20)
	for scan.Scan() {
		line := scan.Bytes()
		if !bytes.Contains(line, []byte(`"flight"`)) {
			continue
		}
		var entry struct {
			Type   string         `json:"type"`
			Flight *journalFlight `json:"flight"`
		}
		if json.Unmarshal(line, &entry) != nil || entry.Type != "flight" || entry.Flight == nil {
			continue
		}
		if entry.Flight.Phase == string(provider.CallEnded) && entry.Flight.Reasoning > 0 {
			total += entry.Flight.Reasoning
		}
	}
	return total
}

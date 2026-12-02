package skills

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// UsesFile is the profile file that keeps which skills each chat turn carried
// (L08 "Used", L09 Uses and Recent uses). One JSON line per turn, appended.
const UsesFile = "skill-uses.jsonl"

// usesMost is how many of the newest turns ReadUses returns.
const usesMost = 4096

// Use is one chat turn that carried skills.
type Use struct {
	At     time.Time `json:"at"`
	Chat   string    `json:"chat,omitempty"`
	Skills []string  `json:"skills"`
}

// RecordUse appends one turn's skills to the profile's log. A turn with no
// skills, or no profile, records nothing.
func RecordUse(profileDir, chat string, names []string, at time.Time) error {
	if profileDir == "" || len(names) == 0 {
		return nil
	}
	line, err := json.Marshal(Use{At: at.UTC(), Chat: chat, Skills: names})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(profileDir, UsesFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// ReadUses is the profile's newest recorded turns, oldest first. A missing
// log is no uses; a line that does not parse is skipped.
func ReadUses(profileDir string) ([]Use, error) {
	f, err := os.Open(filepath.Join(profileDir, UsesFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Use
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		var u Use
		if json.Unmarshal(scan.Bytes(), &u) == nil && len(u.Skills) > 0 {
			out = append(out, u)
		}
	}
	if len(out) > usesMost {
		out = out[len(out)-usesMost:]
	}
	return out, scan.Err()
}

// UseCount is how often name was used: in all, and since since.
func UseCount(uses []Use, name string, since time.Time) (all, recent int, last time.Time) {
	for _, u := range uses {
		for _, n := range u.Skills {
			if strings.EqualFold(n, name) {
				all++
				if !u.At.Before(since) {
					recent++
				}
				if u.At.After(last) {
					last = u.At
				}
				break
			}
		}
	}
	return all, recent, last
}

package automation

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/fsreplace"
)

const briefTimeZoneFile = "brief-time-zone"

type BriefZone struct {
	Owner string `json:"owner,omitempty"`
	Zone  string `json:"zone"`
}

func openBriefZone(root string) (*os.File, error) {
	return fsreplace.Open(filepath.Join(root, briefTimeZoneFile))
}

// ReadBriefZone reads only the confirmed zone, including from older caches.
func ReadBriefZone(root string) BriefZone {
	file, err := openBriefZone(root)
	if err != nil {
		return BriefZone{}
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return BriefZone{}
	}
	var saved struct {
		BriefZone
		Active   string               `json:"active"`
		Profiles map[string]BriefZone `json:"profiles"`
	}
	if json.Unmarshal(data, &saved) != nil {
		return BriefZone{Zone: string(data)}
	}
	if saved.Active != "" {
		saved.Zone = saved.Profiles[saved.Active].Zone
	}
	return saved.BriefZone
}

func BriefTimeZone(root string) *time.Location {
	if name := ReadBriefZone(root).Zone; name != "" && len(name) <= 128 {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone
		}
	}
	return time.Local
}

func SaveBriefZone(root string, zone BriefZone) error {
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".brief-time-zone-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(zone)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return fsreplace.Rename(f.Name(), filepath.Join(root, briefTimeZoneFile))
}

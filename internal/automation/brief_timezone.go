package automation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Agent-Field/codeaf/internal/filelock"
)

const briefTimeZoneFile = "brief-time-zone"

type BriefZonePreference struct {
	Zone string `json:"zone"`
	Rev  int    `json:"rev"`
}

type briefZoneState struct {
	Active   string                         `json:"active"`
	Profiles map[string]BriefZonePreference `json:"profiles"`
}

// BriefTimeZone reads the member preference last confirmed on this device.
func BriefTimeZone(root string) *time.Location {
	data, err := os.ReadFile(filepath.Join(root, briefTimeZoneFile))
	if err != nil {
		return time.Local
	}
	var state briefZoneState
	name := string(data) // The prior format contained just the zone name.
	if json.Unmarshal(data, &state) == nil {
		name = state.Profiles[state.Active].Zone
	}
	if name != "" && len(name) <= 128 {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone
		}
	}
	return time.Local
}

// SaveBriefTimeZone shares the confirmed preference with the separate clock.
// Revisions are comparable only for the same member on the same factory.
// Keep clears as rows so a delayed reply cannot restore a cleared preference.
func SaveBriefTimeZone(root, origin, handle string, pref BriefZonePreference) (BriefZonePreference, error) {
	if origin == "" || handle == "" || pref.Rev < 0 || len(pref.Zone) > 128 {
		return pref, errors.New("invalid brief time zone preference")
	}
	if pref.Zone != "" {
		if _, err := time.LoadLocation(pref.Zone); err != nil {
			return pref, err
		}
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return pref, err
	}
	path := filepath.Join(root, briefTimeZoneFile)
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return pref, err
	}
	defer lock.Close()
	if err := filelock.Lock(lock, true, false); err != nil {
		return pref, err
	}
	defer filelock.Unlock(lock)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return pref, err
	}
	var state briefZoneState
	if json.Unmarshal(data, &state) != nil || state.Profiles == nil {
		state.Profiles = make(map[string]BriefZonePreference)
	}
	digest := sha256.Sum256([]byte(origin + "\x00" + handle))
	key := hex.EncodeToString(digest[:])
	if saved, ok := state.Profiles[key]; ok {
		if saved.Rev > pref.Rev {
			return saved, nil
		}
		if saved.Rev == pref.Rev {
			if state.Active == key {
				return saved, nil
			}
			pref = saved
		}
	}
	state.Active = key
	state.Profiles[key] = pref

	f, err := os.CreateTemp(root, ".brief-time-zone-*")
	if err != nil {
		return pref, err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(state)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return pref, err
	}
	return pref, os.Rename(f.Name(), path)
}

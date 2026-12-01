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

// BriefZoneRequest binds a response to the active credential and selection generation.
type BriefZoneRequest struct {
	owner string
	epoch uint64
}

type briefZoneState struct {
	Owner     string                         `json:"owner"`
	Epoch     uint64                         `json:"epoch"`
	Confirmed string                         `json:"active"`
	Profiles  map[string]BriefZonePreference `json:"profiles"`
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
		name = state.Profiles[state.Confirmed].Zone
	}
	if name != "" && len(name) <= 128 {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone
		}
	}
	return time.Local
}

// BeginBriefTimeZone selects the credential named by a new SR4 request.
// Starting another request for the same credential shares its epoch.
func BeginBriefTimeZone(root, owner string) (BriefZoneRequest, error) {
	var request BriefZoneRequest
	err := editBriefTimeZone(root, func(state *briefZoneState) bool {
		changed := state.Owner != owner
		if changed {
			state.Owner, state.Confirmed = owner, ""
			state.Epoch++
		}
		request = BriefZoneRequest{owner: owner, epoch: state.Epoch}
		return changed
	})
	return request, err
}

// ForgetBriefTimeZone drops the selection only if this credential still owns it.
func ForgetBriefTimeZone(root, owner string) error {
	return editBriefTimeZone(root, func(state *briefZoneState) bool {
		if state.Owner != owner {
			return false
		}
		state.Owner, state.Confirmed = "", ""
		state.Epoch++
		return true
	})
}

// SaveBriefTimeZone applies a confirmed response within its original selection.
// Clears retain their revision. A response never changes the selected credential.
func (request BriefZoneRequest) SaveBriefTimeZone(root, origin, handle string, pref BriefZonePreference) (BriefZonePreference, error) {
	if request.owner == "" || origin == "" || pref.Rev < 0 || len(pref.Zone) > 128 {
		return pref, errors.New("invalid brief time zone preference")
	}
	if pref.Zone != "" {
		if _, err := time.LoadLocation(pref.Zone); err != nil {
			return pref, err
		}
	}
	// Older factories do not include a handle. Scope those replies to their
	// exact credential rather than comparing unrelated members' revisions.
	key := request.owner
	if handle != "" {
		digest := sha256.Sum256([]byte(origin + "\x00" + handle))
		key = hex.EncodeToString(digest[:])
	}
	err := editBriefTimeZone(root, func(state *briefZoneState) bool {
		if state.Owner != request.owner || state.Epoch != request.epoch {
			return false
		}
		// Keep using the known member scope if this credential receives an
		// older response shape during a rolling server downgrade.
		if handle == "" && state.Confirmed != "" {
			key = state.Confirmed
		}
		if state.Confirmed != "" && state.Confirmed != request.owner && state.Confirmed != key {
			return false
		}
		if key != request.owner && state.Confirmed == request.owner {
			if legacy := state.Profiles[request.owner]; legacy.Rev > pref.Rev {
				pref = legacy
			}
		}
		if saved, ok := state.Profiles[key]; ok && saved.Rev >= pref.Rev {
			pref = saved
			if state.Confirmed == key {
				return false
			}
		}
		state.Confirmed = key
		state.Profiles[key] = pref
		return true
	})
	return pref, err
}

func editBriefTimeZone(root string, edit func(*briefZoneState) bool) error {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	path := filepath.Join(root, briefTimeZoneFile)
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := filelock.Lock(lock, true, false); err != nil {
		return err
	}
	defer filelock.Unlock(lock)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var state briefZoneState
	if json.Unmarshal(data, &state) != nil || state.Profiles == nil {
		state.Profiles = make(map[string]BriefZonePreference)
	}
	if !edit(&state) {
		return nil
	}

	f, err := os.CreateTemp(root, ".brief-time-zone-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(state)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

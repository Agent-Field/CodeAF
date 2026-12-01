package automation

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

const briefTimeZoneFile = "brief-time-zone"

// BriefTimeZone reads the member preference last confirmed on this device.
func BriefTimeZone(root string) *time.Location {
	if data, err := os.ReadFile(filepath.Join(root, briefTimeZoneFile)); err == nil && len(data) > 0 && len(data) <= 128 {
		if zone, err := time.LoadLocation(string(data)); err == nil {
			return zone
		}
	}
	return time.Local
}

// SaveBriefTimeZone shares the confirmed preference with the separate clock
// process. An empty preference restores the device zone.
func SaveBriefTimeZone(root, name string) error {
	path := filepath.Join(root, briefTimeZoneFile)
	if name == "" {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if _, err := time.LoadLocation(name); err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".brief-time-zone-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(name)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

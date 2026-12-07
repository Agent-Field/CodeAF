//go:build linux

package sessionhost

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/Agent-Field/codeaf/internal/session"
	"golang.org/x/sys/unix"
)

type phoneQuestion struct {
	ID    uint64    `json:"id"`
	Title string    `json:"title"`
	At    time.Time `json:"at"`
}

func (s *supervisor) phoneDir(id string) string {
	return filepath.Join(s.cfg.Data, "phone", id)
}

// The supervisor owns the directory and the isolated chat can write within
// it through its group. Other chat UIDs cannot traverse it.
func (s *supervisor) preparePhoneDir(row sessionRow) error {
	dir := s.phoneDir(row.ID)
	if err := supervisorDir(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := supervisorDir(dir, 0o770); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if int(info.Sys().(*syscall.Stat_t).Gid) == row.UID {
		return nil
	}
	return s.chown(dir, os.Geteuid(), row.UID)
}

func (s *supervisor) readPhoneMetadata(row sessionRow, name string) []byte {
	// The engine UID controls the entry. Refuse symlinks and never wait on a
	// FIFO. Only read a small regular file with the expected owner.
	file, err := os.OpenFile(filepath.Join(s.phoneDir(row.ID), name), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !s.isOwner(info, row.UID) {
		return nil
	}
	const maxMetadata = 4096
	raw, err := io.ReadAll(io.LimitReader(file, maxMetadata+1))
	if err != nil || len(raw) > maxMetadata {
		return nil
	}
	return raw
}

func (s *supervisor) readPhoneTitle(row sessionRow) string {
	if title := cleanTitle(string(s.readPhoneMetadata(row, "title"))); title != "" {
		return title
	}
	return row.Title
}

func (s *supervisor) readPhoneQuestion(row sessionRow, pids []int) *phoneQuestion {
	raw := s.readPhoneMetadata(row, "question.json")
	var claim struct {
		phoneQuestion
		PID       int       `json:"pid"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if json.Unmarshal(raw, &claim) != nil || claim.ID == 0 || claim.Title == "" || !slices.Contains(pids, claim.PID) {
		return nil
	}
	age := s.now().Sub(claim.UpdatedAt)
	if age < 0 || age > session.PresenceWindow {
		return nil
	}
	return &claim.phoneQuestion
}

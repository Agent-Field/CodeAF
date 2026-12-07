//go:build darwin

package headless

import (
	"github.com/Agent-Field/codeaf/internal/darwinproc"
	"github.com/Agent-Field/codeaf/internal/processgroup"
)

// groupResident is the resident memory every live process of the group holds.
func groupResident(pgid int) int64 {
	var sum int64
	for _, pid := range processgroup.Members(pgid) {
		if info, err := darwinproc.Task(pid); err == nil {
			sum += int64(info.Resident)
		}
	}
	return sum
}

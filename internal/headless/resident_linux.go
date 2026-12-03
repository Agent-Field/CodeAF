//go:build linux

package headless

import (
	"os"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/processgroup"
)

var pageSize = int64(os.Getpagesize())

// groupResident is the resident memory every live process of the group holds.
func groupResident(pgid int) int64 {
	var sum int64
	for _, pid := range processgroup.Members(pgid) {
		raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm")
		if err != nil {
			continue
		}
		fields := strings.Fields(string(raw))
		if len(fields) < 2 {
			continue
		}
		if pages, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
			sum += pages * pageSize
		}
	}
	return sum
}

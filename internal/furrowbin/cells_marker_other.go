//go:build !unix && !windows

package furrowbin

import (
	"errors"
	"os"
)

// Treat the marker as a miss where the open cannot safely reject replacements.
func openCellsFile(string) (*os.File, error) { return nil, errors.ErrUnsupported }

func cellsMarkerOwned(os.FileInfo) bool { return false }

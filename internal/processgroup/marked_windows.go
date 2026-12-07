//go:build windows

package processgroup

// ReapMarked has nothing to do on Windows: a launch's Job Object already
// holds every process it starts, however it detaches.
func ReapMarked(name, value string) int { return 0 }

type MarkedTree struct{}

func CaptureMarked(string, string) *MarkedTree { return &MarkedTree{} }
func (*MarkedTree) Reap() int                  { return 0 }

// ReapUnder has nothing to do on Windows, for ReapMarked's reason.
func ReapUnder(string) int { return 0 }

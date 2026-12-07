package headless

import (
	"slices"
	"testing"
)

// A STEP'S SCREENSHOT NEEDS NO IOSURFACE. Inside a Factory step's sandbox on a
// Mac, Chrome could start and `codeaf browser fps` worked, but `browser shot`
// died: the GPU process could not allocate an IOSurface for compositing
// ("Failed to allocate IOSurface of size 1280x800", context lost, exit 8704),
// and a live job's Plan reported the screenshot unprovable (t-fif7). The
// browser composites in software, so a shot needs nothing the sandbox refuses.
func TestTheBrowserCompositesInSoftwareSoAShotNeedsNoIOSurface(t *testing.T) {
	args := launchArgs(Page{Profile: "/tmp/p", Width: 1280, Height: 800})
	if !slices.Contains(args, "--disable-gpu-compositing") {
		t.Fatalf("launch args composite on the GPU: %v", args)
	}
}

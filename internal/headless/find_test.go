package headless

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

func fakePlace(goos string, present ...string) place {
	have := map[string]bool{}
	for _, p := range present {
		have[p] = true
	}
	return place{
		getenv:   func(string) string { return "" },
		home:     "/Users/sam",
		goos:     goos,
		lookPath: func(string) (string, error) { return "", exec.ErrNotFound },
		glob: func(pattern string) ([]string, error) {
			var out []string
			for p := range have {
				if ok, _ := filepath.Match(pattern, p); ok {
					out = append(out, p)
				}
			}
			return out, nil
		},
		runnable: func(p string) bool { return have[p] },
	}
}

// A Mac's installed Chrome is found first; with none, Playwright's newest
// headless shell; with neither, the step is told so.
func TestFindTakesTheInstalledChromeThenPlaywrightsNewest(t *testing.T) {
	chrome := "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	old := "/Users/sam/Library/Caches/ms-playwright/chromium_headless_shell-1148/chrome-mac/headless_shell"
	newer := "/Users/sam/Library/Caches/ms-playwright/chromium_headless_shell-1155/chrome-mac/headless_shell"
	if got, err := find(fakePlace("darwin", chrome, old, newer)); err != nil || got != chrome {
		t.Fatalf("got %q %v, want the installed Chrome", got, err)
	}
	if got, err := find(fakePlace("darwin", old, newer)); err != nil || got != newer {
		t.Fatalf("got %q %v, want Playwright's newest", got, err)
	}
	if _, err := find(fakePlace("darwin")); !errors.Is(err, ErrNoBrowser) {
		t.Fatalf("got %v, want no browser", err)
	}
}

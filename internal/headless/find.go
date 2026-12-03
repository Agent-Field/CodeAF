package headless

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// BrowserEnv names a browser to use in place of the ones [Find] looks for.
const BrowserEnv = "CODEAF_BROWSER"

// ErrNoBrowser is [Find] finding none.
var ErrNoBrowser = errors.New("no Chrome or Chromium is installed on this computer (set " + BrowserEnv + " to one)")

// place is where [Find] looks: the environment, the home folder, the system,
// and the file system. A test hands it a made-up one.
type place struct {
	getenv   func(string) string
	home     string
	goos     string
	lookPath func(string) (string, error)
	glob     func(string) ([]string, error)
	runnable func(string) bool
}

// Find answers the headless browser this computer has: CODEAF_BROWSER, then
// an installed Chrome or Chromium, then the newest one Playwright downloaded.
func Find() (string, error) {
	home, _ := os.UserHomeDir()
	return find(place{getenv: os.Getenv, home: home, goos: runtime.GOOS, lookPath: exec.LookPath, glob: filepath.Glob, runnable: runnable})
}

func runnable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

func find(p place) (string, error) {
	if named := strings.TrimSpace(p.getenv(BrowserEnv)); named != "" {
		if p.runnable(named) {
			return named, nil
		}
		return "", errors.New(BrowserEnv + " names " + named + ", which is not a program this computer can run")
	}
	var fixed, words, patterns []string
	switch p.goos {
	case "darwin":
		for _, root := range []string{"/Applications", filepath.Join(p.home, "Applications")} {
			fixed = append(fixed,
				filepath.Join(root, "Google Chrome.app/Contents/MacOS/Google Chrome"),
				filepath.Join(root, "Chromium.app/Contents/MacOS/Chromium"),
				filepath.Join(root, "Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"))
		}
		cache := filepath.Join(p.home, "Library/Caches/ms-playwright")
		patterns = []string{
			filepath.Join(cache, "chromium_headless_shell-*/*/headless_shell"),
			filepath.Join(cache, "chromium_headless_shell-*/*/chrome-headless-shell"),
			filepath.Join(cache, "chromium-*/*/Chromium.app/Contents/MacOS/Chromium"),
			filepath.Join(cache, "chromium-*/*/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"),
		}
	case "linux":
		words = []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"}
		cache := filepath.Join(p.home, ".cache/ms-playwright")
		patterns = []string{
			filepath.Join(cache, "chromium_headless_shell-*/*/headless_shell"),
			filepath.Join(cache, "chromium_headless_shell-*/*/chrome-headless-shell"),
			filepath.Join(cache, "chromium-*/*/chrome"),
		}
	}
	for _, path := range fixed {
		if p.runnable(path) {
			return path, nil
		}
	}
	for _, word := range words {
		if path, err := p.lookPath(word); err == nil {
			return path, nil
		}
	}
	for _, pattern := range patterns {
		found, _ := p.glob(pattern)
		// The newest download last: Playwright numbers its revisions.
		sort.Strings(found)
		for i := len(found) - 1; i >= 0; i-- {
			if p.runnable(found[i]) {
				return found[i], nil
			}
		}
	}
	return "", ErrNoBrowser
}

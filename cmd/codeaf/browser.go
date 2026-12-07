// The browser command: a headless Chrome or Chromium for a Factory step's
// proof (t-fif7). `codeaf browser shot` saves a screenshot of a page and
// `codeaf browser fps` measures the frames per second it draws. It opens only
// a file or a page served on this computer, keeps the browser's profile in the
// step's own temp folder, and stops the browser at its wall time or memory
// limit with its whole process group (internal/headless).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/headless"
)

// browserUsage is the one line a step's brief and `--help` both teach.
const browserUsage = "codeaf browser shot PAGE OUT.png [--size 1280x800] [--wait 1s] | codeaf browser fps PAGE [--seconds 5] | codeaf browser which"

func runBrowser(args []string) error {
	if len(args) == 0 {
		return wrongCall("say shot, fps or which: " + browserUsage)
	}
	verb, rest := args[0], args[1:]
	flags := commandFlags("browser " + verb)
	size := flags.String("size", "1280x800", "the viewport, WIDTHxHEIGHT in CSS pixels")
	wait := flags.Duration("wait", time.Second, "how long the page draws after it loads, before it is shot or measured")
	seconds := flags.Float64("seconds", 5, "fps: how long to count frames")
	limit := flags.Duration("timeout", headless.DefaultLimits.Wall, "the browser's wall-time limit")
	memory := flags.Int("memory-mb", int(headless.DefaultLimits.MemoryBytes>>20), "the browser's memory limit, in MB")
	if err := parseCommandFlags(flags, reorder(flags, rest)); err != nil {
		return err
	}
	browser, err := headless.Find()
	if verb == "which" {
		if err != nil {
			return err
		}
		fmt.Println(browser)
		return nil
	}
	if verb != "shot" && verb != "fps" {
		return wrongCall("say shot, fps or which: " + browserUsage)
	}
	if err != nil {
		return err
	}
	positionals := flags.Args()
	want := map[string]int{"shot": 2, "fps": 1}[verb]
	if len(positionals) != want {
		return wrongCall(browserUsage)
	}
	page, err := headless.PageURL(positionals[0])
	if err != nil {
		return err
	}
	width, height, err := parseSize(*size)
	if err != nil {
		return err
	}
	profile, err := os.MkdirTemp("", "codeaf-browser-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(profile)
	p := headless.Page{URL: page, Width: width, Height: height, Settle: *wait, Profile: profile}
	lim := headless.Limits{Wall: *limit, MemoryBytes: int64(*memory) << 20}
	ctx := context.Background()
	switch verb {
	case "shot":
		out := positionals[1]
		png, err := headless.Shot(ctx, browser, p, lim)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, png, 0o644); err != nil {
			return err
		}
		fmt.Printf("saved %s (%dx%d) of %s\n", out, width, height, page)
	case "fps":
		window := time.Duration(*seconds * float64(time.Second))
		if window <= 0 {
			return errors.New("--seconds must be more than 0")
		}
		fps, err := headless.MeasureFPS(ctx, browser, p, window, lim)
		if err != nil {
			return err
		}
		fmt.Printf("%.1f fps over %.1fs (%d frames, worst frame %.1f ms) in headless %s, software rendering, %dx%d, %s\n",
			fps.PerSecond(), fps.Seconds, fps.Frames, fps.WorstFrameMS, filepath.Base(browser), width, height, page)
	}
	return nil
}

func parseSize(s string) (int, int, error) {
	w, h, ok := strings.Cut(strings.ToLower(strings.TrimSpace(s)), "x")
	width, errW := strconv.Atoi(w)
	height, errH := strconv.Atoi(h)
	if !ok || errW != nil || errH != nil || width < 1 || height < 1 || width > 7680 || height > 4320 {
		return 0, 0, fmt.Errorf("--size %q is not WIDTHxHEIGHT, such as 1280x800", s)
	}
	return width, height, nil
}

// stepCLIEnv names, in a Factory step's commands, the codeaf that runs the
// step.
const stepCLIEnv = "CODEAF_CLI"

// stepBrowserBrief is the line a step's brief adds when this computer has a
// headless browser, "" when it has none: the step learns it can take
// screenshots and measure fps instead of reporting that no browser runs here.
func stepBrowserBrief(find func() (string, error)) string {
	if _, err := find(); err != nil {
		return ""
	}
	return "\n\nA headless browser runs here, inside your sandbox, for screenshots and frame rates: " +
		"`\"$" + stepCLIEnv + "\" browser shot PAGE OUT.png` saves a screenshot and `\"$" + stepCLIEnv + "\" browser fps PAGE` measures frames per second. " +
		"PAGE is a file or a page you serve on localhost; each run stops after 60s or 2 GB. Use it to show visual and fps claims."
}

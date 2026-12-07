package headless

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Page is what one launch looks at and how.
type Page struct {
	// URL is a file:// page or one served on this computer (localhost).
	URL string
	// Width and Height are the viewport in CSS pixels.
	Width, Height int
	// Settle is how long the page draws after it loaded, before it is shot
	// or measured.
	Settle time.Duration
	// Profile is the folder the browser keeps its profile in: inside the
	// step's own work folder or temp folder, never the person's.
	Profile string
}

// FPS is a page's measured frame rate.
type FPS struct {
	Frames  int
	Seconds float64
	// WorstFrameMS is the longest gap between two frames.
	WorstFrameMS float64
}

// PerSecond is the frames per second measured.
func (f FPS) PerSecond() float64 {
	if f.Seconds <= 0 {
		return 0
	}
	return float64(f.Frames) / f.Seconds
}

// PageURL reads what a person typed as a page: a path to a file is that
// file's file:// address; an address must be file:// or on this computer.
func PageURL(arg string) (string, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", errors.New("name a page: a file, or an address on this computer such as http://localhost:5173")
	}
	if !strings.Contains(arg, "://") {
		abs, err := filepath.Abs(arg)
		if err != nil {
			return "", err
		}
		if _, err := os.Stat(abs); err != nil {
			return "", fmt.Errorf("%s: no such file", arg)
		}
		return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String(), nil
	}
	u, err := url.Parse(arg)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "file":
		return u.String(), nil
	case "http", "https":
		if isLocal(u.Hostname()) {
			return u.String(), nil
		}
	}
	return "", fmt.Errorf("%s is not on this computer: the browser opens files and localhost only", arg)
}

func isLocal(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// launchArgs is the browser's command line: headless, its profile in the
// step's folder, no first-run, no crash reporter, software rendering and
// compositing so it needs no GPU or IOSurface, and every name but this computer's own unresolvable, so a
// page can reach only localhost. Chrome's own sandbox is off because the step
// runs it inside the job's sandbox already, which a second one nested inside
// cannot start under; Playwright launches it the same way.
func launchArgs(p Page) []string {
	return []string{
		"--headless=new",
		"--remote-debugging-pipe",
		"--user-data-dir=" + p.Profile,
		"--no-first-run", "--no-default-browser-check", "--no-sandbox",
		"--disable-crash-reporter", "--disable-breakpad", "--disable-extensions",
		"--disable-background-networking", "--disable-component-update", "--disable-sync",
		"--disable-background-timer-throttling", "--disable-renderer-backgrounding", "--disable-backgrounding-occluded-windows",
		"--use-angle=swiftshader", "--enable-unsafe-swiftshader",
		// Composite in software: inside a step's sandbox on a Mac the GPU
		// process cannot allocate an IOSurface, and a shot died there (t-fif7).
		"--disable-gpu-compositing",
		"--host-resolver-rules=MAP * ~NOTFOUND , EXCLUDE localhost",
		fmt.Sprintf("--window-size=%d,%d", p.Width, p.Height),
		"about:blank",
	}
}

// Shot opens the page in the browser and answers a PNG of its viewport.
func Shot(ctx context.Context, browser string, p Page, lim Limits) ([]byte, error) {
	var png []byte
	err := drive(ctx, browser, p, lim, func(s *cdpSession) error {
		var shot struct {
			Data string `json:"data"`
		}
		if err := s.call("Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
			return err
		}
		var err error
		png, err = base64.StdEncoding.DecodeString(shot.Data)
		return err
	})
	return png, err
}

// fpsScript counts animation frames for ms milliseconds, after the first.
const fpsScript = `new Promise(done => {
  const ms = %d; let frames = 0, first = 0, last = 0, worst = 0;
  function frame(t) {
    if (!first) { first = last = t; } else { frames++; worst = Math.max(worst, t - last); last = t; }
    if (t - first < ms) requestAnimationFrame(frame); else done({frames, ms: t - first, worst});
  }
  requestAnimationFrame(frame);
})`

// MeasureFPS opens the page and counts the frames it draws over the window.
func MeasureFPS(ctx context.Context, browser string, p Page, window time.Duration, lim Limits) (FPS, error) {
	var out FPS
	err := drive(ctx, browser, p, lim, func(s *cdpSession) error {
		var res struct {
			Result struct {
				Value struct {
					Frames int     `json:"frames"`
					MS     float64 `json:"ms"`
					Worst  float64 `json:"worst"`
				} `json:"value"`
			} `json:"result"`
			Exception *struct {
				Text string `json:"text"`
			} `json:"exceptionDetails"`
		}
		params := map[string]any{"expression": fmt.Sprintf(fpsScript, window.Milliseconds()), "awaitPromise": true, "returnByValue": true}
		if err := s.call("Runtime.evaluate", params, &res); err != nil {
			return err
		}
		if res.Exception != nil {
			return errors.New("the page could not be measured: " + res.Exception.Text)
		}
		v := res.Result.Value
		out = FPS{Frames: v.Frames, Seconds: v.MS / 1000, WorstFrameMS: v.Worst}
		return nil
	})
	return out, err
}

// drive launches the browser inside its limits, opens the page in a tab,
// lets it settle, and hands the tab to work. The browser ends with drive.
func drive(ctx context.Context, browser string, p Page, lim Limits, work func(*cdpSession) error) error {
	if p.Width <= 0 || p.Height <= 0 {
		p.Width, p.Height = 1280, 800
	}
	if p.Profile == "" {
		return errors.New("the browser needs a profile folder")
	}
	if err := os.MkdirAll(p.Profile, 0o700); err != nil {
		return err
	}
	// The browser reads commands on its fd 3 and answers on its fd 4.
	toBrowser, commands, err := os.Pipe()
	if err != nil {
		return err
	}
	answers, fromBrowser, err := os.Pipe()
	if err != nil {
		toBrowser.Close()
		commands.Close()
		return err
	}
	cmd := exec.Command(browser, launchArgs(p)...) //codeaf:plumbing the step's own headless browser, bounded by Run
	cmd.ExtraFiles = []*os.File{toBrowser, fromBrowser}
	var stderr tail
	cmd.Stderr = &stderr

	b, err := Start(cmd, lim)
	// The browser holds its own copies of its ends once it has started.
	toBrowser.Close()
	fromBrowser.Close()
	if err != nil {
		commands.Close()
		answers.Close()
		return fmt.Errorf("the browser did not start: %w", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ended := make(chan Ended, 1)
	go func() { ended <- b.Wait(runCtx) }()

	conn := newCDP(commands, answers)
	workErr := make(chan error, 1)
	go func() { workErr <- conn.session(p, work) }()
	select {
	case err := <-workErr:
		conn.close()
		cancel()
		end := <-ended
		if err != nil {
			if end.TimedOut || end.OverMemory {
				return errors.New(end.Error())
			}
			return withStderr(err, stderr.String())
		}
		return nil
	case end := <-ended:
		conn.close()
		if msg := end.Error(); msg != "" {
			return withStderr(errors.New(msg), stderr.String())
		}
		return withStderr(errors.New("the browser ended before the page was ready"), stderr.String())
	}
}

func withStderr(err error, said string) error {
	said = strings.TrimSpace(said)
	if said == "" {
		return err
	}
	return fmt.Errorf("%w\nthe browser said: %s", err, said)
}

// tail keeps the last few kilobytes a browser wrote to stderr.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if over := len(t.buf) - 4096; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// ── the DevTools protocol over the browser's pipe ──────────────────────────

type cdpMessage struct {
	ID        int             `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Params    any             `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type cdp struct {
	w       io.WriteCloser
	r       io.ReadCloser
	mu      sync.Mutex
	next    int
	waiting map[int]chan cdpMessage
	events  chan cdpMessage
	gone    chan struct{}
}

func newCDP(w io.WriteCloser, r io.ReadCloser) *cdp {
	c := &cdp{w: w, r: r, waiting: map[int]chan cdpMessage{}, events: make(chan cdpMessage, 64), gone: make(chan struct{})}
	go c.read()
	return c
}

func (c *cdp) read() {
	defer close(c.gone)
	in := bufio.NewReader(c.r)
	for {
		raw, err := in.ReadBytes(0)
		if err != nil {
			return
		}
		var m cdpMessage
		if json.Unmarshal(raw[:len(raw)-1], &m) != nil {
			continue
		}
		if m.ID == 0 {
			select {
			case c.events <- m:
			default:
			}
			continue
		}
		c.mu.Lock()
		ch := c.waiting[m.ID]
		delete(c.waiting, m.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- m
		}
	}
}

func (c *cdp) close() {
	_ = c.w.Close()
	_ = c.r.Close()
}

func (c *cdp) call(session, method string, params any, out any) error {
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan cdpMessage, 1)
	c.waiting[id] = ch
	c.mu.Unlock()
	raw, err := json.Marshal(cdpMessage{ID: id, Method: method, SessionID: session, Params: params})
	if err != nil {
		return err
	}
	if _, err := c.w.Write(append(raw, 0)); err != nil {
		return fmt.Errorf("the browser stopped listening: %w", err)
	}
	select {
	case m := <-ch:
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil && len(m.Result) > 0 {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-c.gone:
		return errors.New("the browser closed before it answered " + method)
	}
}

// cdpSession is one tab.
type cdpSession struct {
	c  *cdp
	id string
}

func (s *cdpSession) call(method string, params, out any) error {
	return s.c.call(s.id, method, params, out)
}

// session opens a tab sized to the page, loads it, lets it settle and hands
// it to work.
func (c *cdp) session(p Page, work func(*cdpSession) error) error {
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := c.call("", "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		return err
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := c.call("", "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		return err
	}
	s := &cdpSession{c: c, id: attached.SessionID}
	if err := s.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": p.Width, "height": p.Height, "deviceScaleFactor": 1, "mobile": false}, nil); err != nil {
		return err
	}
	if err := s.call("Page.enable", nil, nil); err != nil {
		return err
	}
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := s.call("Page.navigate", map[string]any{"url": p.URL}, &nav); err != nil {
		return err
	}
	if nav.ErrorText != "" {
		return fmt.Errorf("the page did not open: %s", nav.ErrorText)
	}
	if err := s.waitLoaded(); err != nil {
		return err
	}
	time.Sleep(p.Settle)
	err := work(s)
	_ = c.call("", "Browser.close", nil, nil)
	return err
}

// waitLoaded waits for the page's load event.
func (s *cdpSession) waitLoaded() error {
	for {
		select {
		case m := <-s.c.events:
			if m.Method == "Page.loadEventFired" && m.SessionID == s.id {
				return nil
			}
		case <-s.c.gone:
			return errors.New("the browser closed while the page loaded")
		}
	}
}

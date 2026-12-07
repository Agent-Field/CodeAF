package headless

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// With CODEAF_BROWSER_IT=1 and a Chrome or Chromium on this computer, a real
// browser takes a screenshot of a page and measures the frames it draws.
func TestARealBrowserShootsAPageAndMeasuresItsFPS(t *testing.T) {
	if os.Getenv("CODEAF_BROWSER_IT") != "1" {
		t.Skip("set CODEAF_BROWSER_IT=1 to launch a real browser")
	}
	browser, err := Find()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	page := filepath.Join(dir, "spin.html")
	if err := os.WriteFile(page, []byte(`<!doctype html><body style="background:#123"><canvas id=c width=200 height=200></canvas><script>
const g=document.getElementById('c').getContext('2d');let a=0;(function f(){a+=.05;g.fillStyle='#123';g.fillRect(0,0,200,200);g.fillStyle='#fc0';g.save();g.translate(100,100);g.rotate(a);g.fillRect(-50,-50,100,100);g.restore();requestAnimationFrame(f)})()</script>`), 0o644); err != nil {
		t.Fatal(err)
	}
	url, err := PageURL(page)
	if err != nil {
		t.Fatal(err)
	}
	p := Page{URL: url, Width: 640, Height: 400, Settle: 200 * time.Millisecond, Profile: filepath.Join(dir, "profile")}
	lim := Limits{Wall: 60 * time.Second, MemoryBytes: 2 << 30}
	png, err := Shot(context.Background(), browser, p, lim)
	if err != nil {
		t.Fatalf("shot: %v", err)
	}
	if !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatalf("the shot is not a PNG (%d bytes)", len(png))
	}
	fps, err := MeasureFPS(context.Background(), browser, p, 2*time.Second, lim)
	if err != nil {
		t.Fatalf("fps: %v", err)
	}
	if fps.PerSecond() < 10 || fps.Seconds < 1.5 {
		t.Fatalf("measured %+v (%.1f fps)", fps, fps.PerSecond())
	}
	t.Logf("%.1f fps over %.1fs with %s", fps.PerSecond(), fps.Seconds, browser)
}

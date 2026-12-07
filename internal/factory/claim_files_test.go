package factory_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A screenshot the proof step names by its checkout-relative path is read
// whole, identified by its content and described from its bytes.
func TestReadClaimFileDescribesAScreenshotFromItsBytes(t *testing.T) {
	work, scratch := t.TempDir(), t.TempDir()
	data := pngBytes(t, 1280, 800)
	// The extension lies; the media must come from the bytes.
	if err := os.WriteFile(filepath.Join(work, "proof-live.txt"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	file, got, err := factory.ReadClaimFile([]string{work, scratch}, "proof-live.txt")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	want := factory.ClaimFile{ID: hex.EncodeToString(sum[:]), Name: "proof-live.txt", Media: "image/png", Size: int64(len(data)), Width: 1280, Height: 800}
	if file != want {
		t.Fatalf("file = %+v, want %+v", file, want)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("bytes differ from the file's")
	}
}

// An absolute path inside the step's scratch folder is the step's own; a
// log is text with no dimensions.
func TestReadClaimFileTakesAnAbsolutePathInScratch(t *testing.T) {
	work, scratch := t.TempDir(), t.TempDir()
	path := filepath.Join(scratch, "run.log")
	if err := os.WriteFile(path, []byte("ok 12 tests\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, _, err := factory.ReadClaimFile([]string{work, scratch}, path)
	if err != nil {
		t.Fatal(err)
	}
	if file.Name != "run.log" || !strings.HasPrefix(file.Media, "text/plain") || file.Width != 0 || file.Height != 0 {
		t.Fatalf("file = %+v", file)
	}
}

// Every refusal names what the step can put right.
func TestReadClaimFileRefusals(t *testing.T) {
	work, scratch, outside := t.TempDir(), t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.png")
	if err := os.WriteFile(secret, pngBytes(t, 2, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(work, "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "out")); err != nil {
		t.Fatal(err)
	}
	big, err := os.Create(filepath.Join(work, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(factory.ClaimFileMost + 1); err != nil {
		t.Fatal(err)
	}
	big.Close()
	if err := os.Mkdir(filepath.Join(work, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, says string }{
		{"../" + filepath.Base(outside) + "/secret.png", "outside"},
		{secret, "outside"},
		{"link.png", "outside"},
		{"out/secret.png", "outside"},
		{"missing.png", "no file"},
		{"big.bin", "8 MB"},
		{"folder", "not a file"},
		{"", "no file"},
	} {
		_, _, err := factory.ReadClaimFile([]string{work, scratch}, c.path)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("ReadClaimFile(%q) = %v, want an error saying %q", c.path, err, c.says)
		}
	}
}

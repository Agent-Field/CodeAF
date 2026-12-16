package verification

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRanOutsideReadsOnlyALiteralCdOutOfTheCheckout(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "scratch", "base2", "gone")
	for command, want := range map[string]string{
		"cd " + elsewhere + " && pytest -q":                 elsewhere,
		"cd '" + elsewhere + "' && make test; true":         elsewhere,
		"cd " + filepath.Join(dir, "nested") + " && pytest": "",
		"cd " + dir + " && pytest":                          "",
		"cd " + link + "/nested && pytest":                  "",
		"cd nested && pytest":                               "",
		"cd $BASE && pytest":                                "",
		"cd " + elsewhere + "; pytest":                      "",
		"cd " + elsewhere:                                   "",
		"pytest -q":                                         "",
		"cd " + elsewhere + " && pytest\nrm -rf x":          "",
	} {
		got, outside := RanOutside(command, dir)
		if got != want || outside != (want != "") {
			t.Errorf("RanOutside(%q) = %q, %v; want %q", command, got, outside, want)
		}
	}
}

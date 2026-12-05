package service

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// What Open does to services.json is the contract here, in what a person or an
// older or newer codeaf can see of the file: it is there after the first start,
// it is the same bytes a start has always written, a start that would change
// nothing leaves the file alone, and a start that would change something, or
// finds a file that is not exactly what is written, writes it as before.

// startupStore is the exact file a supervisor has always written for a home
// with no service and no consent on a machine whose boot is "boot-1".
const startupStore = `{"version":1,"boot":"boot-1","seq":0,"services":null}`

// opened is one Open of a store folder, with what it wrote to services.json.
type opened struct {
	*Supervisor
	wrote [][]byte
}

// openStore opens the store the way the app does, counting the writes the open
// itself makes (and every one after it, until the test closes it).
func openStore(t *testing.T, dir string) *opened {
	t.Helper()
	o := &opened{}
	s, err := Open(Options{Dir: dir, Runtime: newFakeRuntime(), Clock: newFakeClock(), write: func(dir string, raw []byte) error {
		o.wrote = append(o.wrote, append([]byte(nil), raw...))
		return writeStore(dir, raw)
	}})
	if err != nil {
		t.Fatal(err)
	}
	o.Supervisor = s
	settle(t, s)
	return o
}

func storeBytes(t *testing.T, dir string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, storeFile))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".services-") {
			names = append(names, e.Name())
		}
	}
	return names
}

// wroteOnce holds a start to having written the file exactly once, with the
// bytes it has on disk afterwards.
func wroteOnce(t *testing.T, o *opened, dir string) {
	t.Helper()
	if len(o.wrote) != 1 || !bytes.Equal(o.wrote[0], storeBytes(t, dir)) {
		t.Fatalf("a start that had to change the file wrote %d times; the file holds %s", len(o.wrote), storeBytes(t, dir))
	}
}

// A fresh home gets its file, with the bytes it has always had.
func TestOpenOnAFreshHomeWritesTheStartupStore(t *testing.T) {
	dir := t.TempDir()
	o := openStore(t, dir)
	o.Close()
	wroteOnce(t, o, dir)
	if got := string(storeBytes(t, dir)); got != startupStore {
		t.Fatalf("services.json = %s, want %s", got, startupStore)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dir, storeFile)); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("services.json mode = %v (%v), want 0600", info.Mode().Perm(), err)
		}
	}
}

// A start that would write exactly what is there writes nothing, and leaves no
// temporary file behind.
func TestOpenLeavesAStoreThatWouldNotChangeAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a start on Windows writes the file as it always did")
	}
	dir := t.TempDir()
	openStore(t, dir).Close()
	for range 3 {
		o := openStore(t, dir)
		o.Close()
		if len(o.wrote) != 0 {
			t.Fatalf("a start that changed nothing wrote services.json: %s", o.wrote[0])
		}
	}
	if got := string(storeBytes(t, dir)); got != startupStore {
		t.Fatalf("services.json = %s, want %s", got, startupStore)
	}
	if left := leftovers(t, dir); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}

// A store with a kept service: the start that finds it still running changes it
// (it is taken back, and says so) and writes; the next one finds it as it left
// it and does not.
func TestOpenWritesWhenSomethingChangedAndOnlyThen(t *testing.T) {
	h := newHarness(t)
	h.keep("web", PolicyOnFailure)
	h.s.Close()
	kept := storeBytes(t, h.dir)
	reopen := func() *opened {
		o := &opened{}
		s, err := Open(Options{Dir: h.dir, Runtime: h.rt, Clock: h.clock, write: func(dir string, raw []byte) error {
			o.wrote = append(o.wrote, append([]byte(nil), raw...))
			return writeStore(dir, raw)
		}})
		if err != nil {
			t.Fatal(err)
		}
		o.Supervisor = s
		settle(t, s)
		s.Close()
		return o
	}

	first := reopen()
	taken := storeBytes(t, h.dir)
	if len(first.wrote) != 1 || bytes.Equal(taken, kept) || !strings.Contains(string(taken), `"started_how":"`+ReAdopted+`"`) {
		t.Fatalf("a start that took a running service back wrote %d times; before:\n%s\nafter:\n%s", len(first.wrote), kept, taken)
	}
	second := reopen()
	if len(second.wrote) != 0 && runtime.GOOS != "windows" {
		t.Fatalf("a start that found it as it left it wrote again: %s", second.wrote[0])
	}
	if !bytes.Equal(storeBytes(t, h.dir), taken) {
		t.Fatalf("a start that changed nothing changed the file:\n%s\n%s", taken, storeBytes(t, h.dir))
	}
	// What is on disk always parses back to the same image a write would make.
	var image storeImage
	if err := json.Unmarshal(taken, &image); err != nil || image.check() != nil {
		t.Fatalf("services.json is not one codeaf wrote: %v / %v", err, image.check())
	}
	if again, _ := json.Marshal(image); !bytes.Equal(again, taken) {
		t.Fatalf("services.json is not in the canonical form:\n%s\n%s", taken, again)
	}
}

// A boot that is not this boot is a change: the file is written, with this one.
func TestOpenRecordsANewBoot(t *testing.T) {
	dir := t.TempDir()
	openStore(t, dir).Close()
	older := strings.Replace(startupStore, "boot-1", "boot-0", 1) // the same length: a size check alone would miss it
	if err := os.WriteFile(filepath.Join(dir, storeFile), []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	o := openStore(t, dir)
	o.Close()
	wroteOnce(t, o, dir)
	if got := string(storeBytes(t, dir)); got != startupStore {
		t.Fatalf("services.json = %s, want %s", got, startupStore)
	}
}

// A valid file in another layout (indented, as a person or an older build left
// it) is read as it always was and written back in the canonical form.
func TestOpenRewritesAFileThatIsNotInTheCanonicalForm(t *testing.T) {
	dir := t.TempDir()
	openStore(t, dir).Close()
	var image storeImage
	if err := json.Unmarshal([]byte(startupStore), &image); err != nil {
		t.Fatal(err)
	}
	indented, err := json.MarshalIndent(image, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, storeFile), indented, 0o600); err != nil {
		t.Fatal(err)
	}
	o := openStore(t, dir)
	o.Close()
	wroteOnce(t, o, dir)
	if got := string(storeBytes(t, dir)); got != startupStore {
		t.Fatalf("services.json = %s, want %s", got, startupStore)
	}
}

// A file this package could not have written still fails the start, with the
// words it has always used, and is left exactly as found.
func TestOpenRefusesACorruptFileAndLeavesItAlone(t *testing.T) {
	dir := t.TempDir()
	junk := []byte(`{"version":1,"boot":"boot-1","seq":0,"services":[`)
	if err := os.WriteFile(filepath.Join(dir, storeFile), junk, 0o600); err != nil {
		t.Fatal(err)
	}
	wrote := 0
	_, err := Open(Options{Dir: dir, Runtime: newFakeRuntime(), Clock: newFakeClock(), write: func(string, []byte) error { wrote++; return nil }})
	if err == nil || !strings.Contains(err.Error(), "the services file is not readable") {
		t.Fatalf("Open = %v, want the services file is not readable", err)
	}
	if got := storeBytes(t, dir); !bytes.Equal(got, junk) || wrote != 0 {
		t.Fatalf("a refused file was rewritten (%d writes): %s", wrote, got)
	}
}

// The file is private to the person, and nothing else may hold it. One that is
// exactly the right bytes but readable by others, carries a setuid bit, has a
// second name, or is a link to such a file is written again as a private
// regular file with one name.
func TestOpenMakesAnIdenticalButLooseFilePrivateAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a start on Windows writes the file as it always did")
	}
	starts := map[string]func(t *testing.T, path string){
		"readable by others": func(t *testing.T, path string) {
			if err := os.Chmod(path, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a setuid bit": func(t *testing.T, path string) {
			if err := os.Chmod(path, 0o600|os.ModeSetuid); err != nil {
				t.Skipf("this system will not set it: %v", err)
			}
		},
		"a second name": func(t *testing.T, path string) {
			if err := os.Link(path, filepath.Join(filepath.Dir(path), "other-name")); err != nil {
				t.Skipf("this system will not link: %v", err)
			}
		},
		"a link": func(t *testing.T, path string) {
			elsewhere := filepath.Join(t.TempDir(), "elsewhere.json")
			if err := os.WriteFile(elsewhere, []byte(startupStore), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(elsewhere, path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, loosen := range starts {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, storeFile)
			openStore(t, dir).Close()
			loosen(t, path)
			o := openStore(t, dir)
			o.Close()
			wroteOnce(t, o, dir)
			info, err := os.Lstat(path)
			if err != nil || info.Mode() != 0o600 || !storeSingleLink(info) {
				t.Fatalf("services.json is not a private file with one name: %v (%v)", info.Mode(), err)
			}
			if string(storeBytes(t, dir)) != startupStore {
				t.Fatalf("services.json = %s", storeBytes(t, dir))
			}
		})
	}
}

// What Open reads and writes costs a start: the numbers behind the change.
func BenchmarkOpenAnUnchangedStore(b *testing.B) {
	dir := b.TempDir()
	rt, clock := newFakeRuntime(), newFakeClock()
	s, err := Open(Options{Dir: dir, Runtime: rt, Clock: clock})
	if err != nil {
		b.Fatal(err)
	}
	s.Close()
	b.ResetTimer()
	for range b.N {
		s, err := Open(Options{Dir: dir, Runtime: rt, Clock: clock})
		if err != nil {
			b.Fatal(err)
		}
		s.Close()
	}
}

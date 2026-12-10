package serve

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Agent-Field/codeaf/internal/factory/tokens"
)

func TestTokenRowsReuseAnUnchangedFileAndSeeReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Save(path, []tokens.Token{row}); err != nil {
		t.Fatal(err)
	}
	h := &Handler{config: Config{TokensPath: path}}
	first := h.tokenRows()
	if len(first) != 1 {
		t.Fatal("missing token")
	}
	if next := h.tokenRows(); len(next) != 1 || ((runtime.GOOS == "linux" || runtime.GOOS == "darwin") && &first[0] != &next[0]) {
		t.Fatal("unchanged token file was decoded again")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	old := row.Token
	row.Token = "a" + row.Token[1:]
	if row.Token == old {
		row.Token = "b" + row.Token[1:]
	}
	if err := tokens.Save(path, []tokens.Token{row}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken(old); ok {
		t.Fatal("accepted token replaced at the same mtime and size")
	}
	if _, ok := h.identifyToken(row.Token); !ok {
		t.Fatal("new token was not seen")
	}
	// The old projection must remain immutable for concurrent readers.
	if first[0].Token != old {
		t.Fatal("replacement mutated a previous reading")
	}
	// An in-place editor can preserve both size and mtime. The change time
	// must still invalidate the decoding on hosts that cache it.
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old = row.Token
	row.Token = "c" + row.Token[1:]
	body = []byte(strings.Replace(string(body), old, row.Token, 1))
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken(old); ok {
		t.Fatal("accepted token overwritten in place at the same mtime and size")
	}
	if _, ok := h.identifyToken(row.Token); !ok {
		t.Fatal("in-place replacement was not seen")
	}
	if err := tokens.Remove(path, row.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken(row.Token); ok {
		t.Fatal("accepted revoked token")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(h.tokenRows()) != 0 {
		t.Fatal("unreadable file reused cached tokens")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if len(h.tokenRows()) != 0 {
		t.Fatal("removed file reused cached tokens")
	}
	row.Revoked = false
	if err := tokens.Save(path, []tokens.Token{row}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.identifyToken(row.Token); !ok {
		t.Fatal("recreated file was not read")
	}
}

func TestTokenRowsConcurrentReadersAndReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Save(path, []tokens.Token{row}); err != nil {
		t.Fatal(err)
	}
	h := &Handler{config: Config{TokensPath: path}}
	var readers sync.WaitGroup
	defer readers.Wait()
	for range 8 {
		readers.Go(func() {
			for range 100 {
				rows := h.tokenRows()
				if len(rows) != 1 || rows[0].ID != row.ID {
					t.Error("concurrent read lost the atomically replaced token file")
					return
				}
			}
		})
	}
	for i := range 20 {
		next := row
		next.InvitedBy = strings.Repeat("a", i%2+1)
		if err := tokens.Save(path, []tokens.Token{next}); err != nil {
			t.Fatal(err)
		}
		if got := h.tokenRows(); len(got) != 1 || got[0].InvitedBy != next.InvitedBy {
			t.Fatal("read after replacement reused the previous state")
		}
	}
	readers.Wait()
}

func TestTokenRowsUnchangedReadersTakeNoWriteLocks(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("host rereads without change time")
	}
	path := filepath.Join(t.TempDir(), "tokens.json")
	row, err := tokens.Mint()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Save(path, []tokens.Token{row}); err != nil {
		t.Fatal(err)
	}
	h := &Handler{config: Config{TokensPath: path}}
	if len(h.tokenRows()) != 1 {
		t.Fatal("missing token")
	}
	before := h.tokenFile.writes.Load()
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			if len(h.tokenRows()) != 1 {
				t.Error("lost cached token")
			}
		})
	}
	group.Wait()
	if got := h.tokenFile.writes.Load() - before; got != 0 {
		t.Fatalf("unchanged token reads took %d write locks; want zero", got)
	}
}

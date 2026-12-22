package teams

// WORDS THE PERSON APPROVED ON A CARD.
//
// A conversation kept off this computer asks the person before its words reach
// a crew member that can use it (session's team_reach.go). A yes approves
// those exact words, and they are written here, one digest a line, so a reader
// that can use this computer may read them wherever they turn up: the line
// delivered, the digest, team_status. Words that were never on a card are read
// as a neutral phrase there instead.
//
// ONLY A DIGEST IS KEPT, never the words, and nothing is ever taken out: a yes
// stays a yes. A file that cannot be read approves nothing.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/config"
)

// CardedPath is where a profile keeps the digests of the words the person
// approved on a card.
func CardedPath(profileDir string) string {
	return config.ProfilePath(profileDir, filepath.Join("teams", "carded.txt"))
}

// cardedDigest is one text's digest, of its trimmed words.
func cardedDigest(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(sum[:])
}

// Card records texts as approved by the person on a card. Empty texts are
// skipped.
func Card(profileDir string, texts ...string) error {
	var b bytes.Buffer
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		b.WriteString(cardedDigest(text))
		b.WriteByte('\n')
	}
	if b.Len() == 0 {
		return nil
	}
	path := CardedPath(profileDir)
	return lockedAt(path+".lock", lockWait, func() error {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.Write(b.Bytes()); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	})
}

// cardedRead is one read of a carded file, against its stat.
type cardedRead struct {
	size int64
	mod  time.Time
	set  map[string]bool
}

var cardedCache sync.Map // path → cardedRead

// Carded is whether the person approved text, exactly, on a card. It reads
// the file again only when it moved.
func Carded(profileDir string) func(text string) bool {
	path := CardedPath(profileDir)
	set := cardedSet(path)
	return func(text string) bool {
		if strings.TrimSpace(text) == "" {
			return false
		}
		return set[cardedDigest(text)]
	}
}

func cardedSet(path string) map[string]bool {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	if v, ok := cardedCache.Load(path); ok {
		read := v.(cardedRead)
		if read.size == info.Size() && read.mod.Equal(info.ModTime()) {
			return read.set
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			set[line] = true
		}
	}
	cardedCache.Store(path, cardedRead{size: int64(len(raw)), mod: info.ModTime(), set: set})
	return set
}

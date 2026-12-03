// Package furrowbin carries furrow inside codeaf and puts it on disk the first
// time anything wants it.
//
// THE RULING THIS PACKAGE EXISTS FOR IS "NO VARIANCE": every codeaf is a
// codeaf with furrow. Before this, furrow was a program the person went and
// installed, so the four workspace verbs — byte-exact forks that carry the
// dirty tree, the sealed timeline, the restore that puts a .env back — were a
// capability some machines had. Half a product is worse than either half: the
// model cannot plan around a verb that exists on the author's laptop and not on
// the reader's, and the pages that described it had to hedge every sentence. So
// the binary rides along, and the only thing that still varies is whether a
// particular folder has been attached with `furrow watch`.
// Native Windows carries the same engine contract as Linux and macOS.
//
// The bytes get here in three moves, and each one is somewhere else:
//
//  1. pin.json, committed, names the release and the sha256 of every
//     platform's artifact. It is the auditable half and the one source of the
//     version.
//  2. `make build` runs cmd/fetch, which downloads that platform's artifact,
//     checks it against the pin, and stages it gzipped into cache/. The
//     artifact is gitignored — six megabytes of binary in git is six megabytes
//     in every clone forever — and a fetch that cannot happen fails the build
//     out loud, naming the command to run, rather than quietly producing an
//     codeaf without furrow.
//  3. This package embeds cache/ and, on first need, writes the binary out
//     under the state root.
//
// [Ensure] is the whole runtime surface, and internal/furrow is its only
// caller. NOTHING ELSE IN THE TREE KNOWS THE BINARY WAS EMBEDDED: the seam
// stays where it was, a caller still asks internal/furrow whether furrow can
// act on a folder, and the answer's new reason for being yes is not the
// caller's business.
package furrowbin

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/Agent-Field/codeaf/internal/home"
)

// staged holds whatever the build put in cache/ — in a shipped build, exactly
// one gzipped furrow for the platform being built for, and in a fresh clone
// nothing but the README that keeps the folder in git.
//
// THE STAGED FILE IS NAMED FOR ITS PLATFORM ON PURPOSE. A cross-compiled build
// whose cache still holds yesterday's darwin furrow embeds a file this linux
// binary will never ask for, so the mismatch reads as "no furrow embedded" —
// which falls through to PATH — instead of as a binary that confidently
// extracts a Mach-O executable onto a Linux machine and hands the person an
// exec-format error from a program they never installed.
//
//go:embed cache
var staged embed.FS

// ErrNotEmbedded is what [Ensure] answers on a build that carries no furrow for
// this platform — a plain `go build ./...` in a fresh clone, which is a real
// and useful thing to be able to do. It is not the shipped state: `make build`
// fetches first and fails rather than produce one.
var ErrNotEmbedded = errors.New("this codeaf was not built with furrow inside it")

// stagedName is where the build put this platform's furrow, and it is derived
// rather than written down so that the fetcher and the reader cannot disagree.
func stagedName() string {
	return "cache/furrow-" + Platform(runtime.GOOS, runtime.GOARCH) + ".gz"
}

// Embedded reports whether this build carries furrow for the machine it is
// running on. It reads the embedded directory and decompresses nothing, so
// asking is free.
func Embedded() bool {
	_, err := fs.Stat(staged, stagedName())
	return err == nil
}

var (
	ensureMu   sync.Mutex
	ensurePath string
)

// Ensure puts the embedded furrow on disk if it is not already there and
// returns the path to it.
//
// The answer is remembered for the life of the process because it sits in front
// of belt construction, where it is asked once per session, and the first call
// in a fresh state root costs one decompression and one six-megabyte write. A
// remembered path is only trusted while its file is still there: a state root
// that was cleaned or replaced under a long-lived process would otherwise leave
// every later seal spawning a program that no longer exists. The steady state
// is one stat.
func Ensure() (string, error) {
	ensureMu.Lock()
	defer ensureMu.Unlock()
	if ensurePath != "" && installed(ensurePath) {
		return ensurePath, nil
	}
	path, err := extract()
	ensurePath = path
	return path, err
}

// extract is Ensure's one-time body: find the carried bytes, then put them
// where the state root keeps them.
//
// THE STEADY STATE NEVER HOLDS THE ARCHIVE IN MEMORY. The name the file lives
// under is stamped with a hash of the embedded archive, and it used to be
// computed from a copy of those six megabytes made on every start of every
// codeaf process that asked for furrow (including the desktop engine
// when it checks what moving chats needs): a six-megabyte heap allocation that
// raised the process's collector target for as long as it lived, and the
// embedded pages read in on top of it. The hash is now streamed from the
// embedded file in small pieces, which gives the same twelve digits and so the
// same file name, and the bytes are copied out only when that file is not there
// yet and has to be written.
func extract() (string, error) {
	name := stagedName()
	stamp, err := stagedStamp(name)
	if err != nil {
		return "", ErrNotEmbedded
	}
	dir, version := home.Join("bin"), Version()
	if path := installName(dir, version, stamp); installed(path) {
		return path, nil
	}
	archive, err := staged.ReadFile(name)
	if err != nil {
		return "", ErrNotEmbedded
	}
	return extractInto(dir, version, archive)
}

// stagedStamp is [stamp] of the embedded archive at name, read through the file
// rather than into a slice.
func stagedStamp(name string) (string, error) {
	file, err := staged.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	return streamStamp(file)
}

// streamStamp is [stamp] of everything r yields, without holding it.
func streamStamp(r io.Reader) (string, error) {
	hash := sha256.New()
	if _, err := io.Copy(hash, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil))[:stampLength], nil
}

// extractInto is the part with the laws in it, and it takes its directory and
// its version rather than reading them so that the tests can drive every case
// the real one has exactly one of — a fresh state root, a version already
// there, an older version beside it, a root that cannot be written to.
func extractInto(dir, version string, archive []byte) (string, error) {
	// THE PATH IS STAMPED WITH THE VERSION AND THE ARCHIVE'S HASH, AND THAT IS
	// WHAT MAKES REPLACING A RUNNING BINARY IMPOSSIBLE RATHER THAN CAREFUL. A
	// codeaf that carries a different furrow writes a file with a different
	// name; the old one keeps its inode and any furrow still running out of it
	// keeps running. This repo has paid the other bill twice — a binary written
	// over in place is a process killed with signal 9 on macOS the moment it
	// next pages in. The hash is what the version alone cannot say: furrow is
	// built from source now and its version does not move with every change, so
	// a machine holding furrow-0.1.0 would trust the old engine forever.
	path := installPath(dir, version, archive)

	// One stat is the steady state. A file at this path is complete by
	// construction — it got there by rename, below, and a rename either
	// happened or did not — so its existence, its being an ordinary file and
	// its executable bit are the whole check. Hashing six megabytes on every
	// boot to re-learn what the build already verified against the pin would
	// be paying twice for one fact.
	if installed(path) {
		return path, nil
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("make room for furrow in %s: %w", dir, err)
	}

	binary, err := decompress(archive)
	if err != nil {
		return "", err
	}

	// Write somewhere else and move it into place. Two codeafs starting at the
	// same moment each write their own temporary file and each rename it over
	// the same name; the rename is atomic, the loser's bytes are identical to
	// the winner's, and neither ever sees a half-written furrow.
	temporary, err := os.CreateTemp(dir, "furrow-*.partial")
	if err != nil {
		return "", fmt.Errorf("write furrow into %s: %w", dir, err)
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(binary); err != nil {
		temporary.Close()
		return "", fmt.Errorf("write furrow into %s: %w", dir, err)
	}
	if err := temporary.Chmod(0o755); err != nil {
		temporary.Close()
		return "", fmt.Errorf("make furrow executable: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("write furrow into %s: %w", dir, err)
	}
	if err := os.Rename(temporary.Name(), path); err != nil {
		return "", fmt.Errorf("put furrow at %s: %w", path, err)
	}
	return path, nil
}

// installed says the file at path is a complete furrow: an ordinary,
// executable, non-empty file.
func installed(path string) bool {
	info, err := os.Stat(path)
	return err == nil && installedFile(info)
}

func installedFile(info os.FileInfo) bool {
	return info.Mode().IsRegular() && (runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0) && info.Size() > 0
}

// installPath is the one place the extracted file's name is decided:
// furrow-<version>-<stamp>. The stamp is hashed from the embedded archive
// bytes, which Ensure reads once per process, never from the extracted file.
func installPath(dir, version string, archive []byte) string {
	return installName(dir, version, stamp(archive))
}

// installName is installPath for a stamp already in hand.
func installName(dir, version, stamp string) string {
	return filepath.Join(dir, "furrow-"+version+"-"+stamp+executableSuffix())
}

// stamp is the first twelve hex digits of the archive's sha256: enough that two
// engines never share a name, short enough to read in a directory listing.
func stamp(archive []byte) string {
	sum := sha256.Sum256(archive)
	return hex.EncodeToString(sum[:])[:stampLength]
}

const stampLength = 12

// decompress inflates the staged archive. It is a plain gzip stream of the
// artifact's own bytes and nothing else — no container format, because there is
// exactly one file in it and a format would be a second thing to keep in step.
func decompress(archive []byte) ([]byte, error) {
	stream, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("read the embedded furrow: %w", err)
	}
	binary, err := io.ReadAll(stream)
	if err != nil {
		return nil, fmt.Errorf("read the embedded furrow: %w", err)
	}
	if err := stream.Close(); err != nil {
		return nil, fmt.Errorf("read the embedded furrow: %w", err)
	}
	return binary, nil
}

// Compress is what the fetcher stages with, and it lives here rather than in
// the fetcher so that the two halves of the format — who writes it and who
// reads it — are the same twenty lines apart.
func Compress(binary []byte) ([]byte, error) {
	var archive bytes.Buffer
	stream, err := gzip.NewWriterLevel(&archive, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := stream.Write(binary); err != nil {
		return nil, err
	}
	if err := stream.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}

// StagedFileName is the name the fetcher writes inside cache/ for one platform.
// The build needs it for a platform it is cross-compiling to, which is why it
// takes the platform rather than reading runtime's.
func StagedFileName(platform string) string { return "furrow-" + platform + ".gz" }

// executableSuffix lets Windows execute the extracted engine directly (K1).
func executableSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

package furrowbin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Agent-Field/codeaf/internal/env"
)

const CellsUnavailable = "moving chats needs a newer furrow engine than this build carries"

const BinaryEnvVar = "CODEAF_FURROW"

var cellsAvailable = sync.OnceValue(func() bool {
	if binary, configured, err := ConfiguredBinary(); configured {
		return err == nil && probeCells(binary)
	}
	binary, err := Ensure()
	return err == nil && probeManagedCells(binary)
})

// CellsAvailable checks the configured or embedded engine once per process.
// Version strings cannot answer this: the first source engine with these verbs
// still called itself 0.1.0. No PATH fallback may substitute another engine.
func CellsAvailable() bool { return cellsAvailable() }

const (
	// The deadline covers all eleven questions, as it did before caching.
	cellsProbeTimeout = 5 * time.Second
	// A descendant can keep a help command's output pipe open after its parent
	// exits. The wait delay bounds how long the probe waits for that pipe.
	cellsWaitDelay = time.Second
)

// What the probe asks. These are the only spellings of the questions: the
// probe reads them and so does [cellsContract], which is what a remembered yes
// is keyed to, so the two cannot drift apart.
var (
	// cellsRootFlag is what the root help must name: a shared store without
	// named heads would put different chats on the same timeline.
	cellsRootFlag = "--timeline "
	// cellsVerbs are the exchange verbs the engine must answer `--help` for, and
	// they are flattened at the CLI's root.
	cellsVerbs = []string{"export", "published", "want", "import", "rebind", "materialize", "serve", "capture-plan", "sync"}
	// cellsTurnEndFlags are what `hook turn-end --help` must name for changed-path
	// sealing.
	cellsTurnEndFlags = []string{"--changed ", "--changed-stdin", "--cell-dir", "--plan"}
)

// probeCells asks only for help, so discovery cannot create a store, start a
// daemon or send data. The base order and a single deadline preserve which
// engines pass and which questions are reached before a failure.
func probeCells(binary string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), cellsProbeTimeout)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary, args...) //codeaf:plumbing checks the engine's read-only capability contract.
		cmd.WaitDelay = cellsWaitDelay
		return cmd
	}
	// Named heads separate chats on a shared store. Capture tokens and explicit
	// sync prevent an unscreened or non-durable move (C9/U1/U2/C12).
	root, err := command("--help").Output()
	if err != nil || !strings.Contains(string(root), cellsRootFlag) {
		return false
	}
	for _, verb := range cellsVerbs {
		if err := command(verb, "--help").Run(); err != nil {
			return false
		}
	}
	help, err := command("hook", "turn-end", "--help").Output()
	if err != nil {
		return false
	}
	for _, flag := range cellsTurnEndFlags {
		if !strings.Contains(string(help), flag) {
			return false
		}
	}
	return true
}

// cellsContract names what [probeCells] asks, so that a build which asks for
// more or something else cannot trust an answer given to the old questions. The
// leading word is for a change to how the answers are judged rather than to
// what is asked; bump it then.
func cellsContract() string {
	return "cells-contract-2|" + cellsRootFlag + "|" + strings.Join(cellsVerbs, ",") + "|" + strings.Join(cellsTurnEndFlags, ",")
}

// probeManagedCells is only called for an install selected by Ensure, whose
// filename identifies the embedded archive. Resolve directory aliases once so
// the marker and every help command refer to the same absolute path. A link
// replacing the executable itself can still be asked, without a marker.
func probeManagedCells(binary string) bool {
	abs, err := filepath.Abs(binary)
	if err != nil {
		return probeCells(binary)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return probeCells(binary)
	}
	resolved := filepath.Join(dir, filepath.Base(abs))
	before, err := statManagedCells(resolved)
	if err != nil || !installedFile(before) {
		return probeCells(binary)
	}

	stamp := cellsStamp(resolved, before)
	path := filepath.Join(dir, "cells-"+stamp[:24]+".ok")
	if cellsRemembered(path, stamp) {
		return true
	}
	if !probeCells(resolved) {
		return false
	}
	// A replacement or permission change while the questions ran must not
	// publish a YES for an executable that did not answer them.
	after, err := statManagedCells(resolved)
	if err == nil && installedFile(after) && os.SameFile(before, after) &&
		after.Size() == before.Size() && after.ModTime().Equal(before.ModTime()) {
		cellsRemember(path, stamp)
	}
	return true
}

// Use the opened file's identity so SameFile compares the executable before
// and after probing, including on Windows where Lstat can defer fetching it.
func statManagedCells(path string) (os.FileInfo, error) {
	file, err := openCellsFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.Stat()
}

// cellsStamp ties a YES to the managed installation and the exact questions.
// Size and modification time also let a changed installation miss cheaply.
func cellsStamp(binary string, info os.FileInfo) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%s", binary, info.Size(), info.ModTime().UnixNano(), cellsContract())))
	return hex.EncodeToString(sum[:])
}

func validCellsMarker(info os.FileInfo, size int) bool {
	return info.Mode().IsRegular() && info.Size() == int64(size) && cellsMarkerOwned(info)
}

func cellsRemembered(path, stamp string) bool {
	info, err := os.Lstat(path)
	if err != nil || !validCellsMarker(info, len(stamp)) {
		return false
	}
	file, err := openCellsFile(path)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !validCellsMarker(info, len(stamp)) {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(file, int64(len(stamp))+1))
	return err == nil && string(body) == stamp
}

// cellsRemember writes the yes through a temporary file and a rename, as the
// engine's own extraction does, so readers see a complete marker. File errors
// leave the probe's answer intact.
func cellsRemember(path, stamp string) {
	temporary, err := os.CreateTemp(filepath.Dir(path), "cells-*.partial")
	if err != nil {
		return
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.WriteString(stamp); err != nil {
		temporary.Close()
		return
	}
	if temporary.Close() != nil {
		return
	}
	_ = os.Rename(temporary.Name(), path)
}

// OwnedBinary is the engine codeaf vouches for: the configured binary or the
// embedded copy, never PATH. It follows the same owned-engine choice as
// internal/furrow without importing that package's toolbelt dependencies, so
// the on-disk cell layout and the test helpers in internal/cell/celltest can
// ask it from below the packages internal/furrow imports.
func OwnedBinary() (string, error) {
	if binary, configured, err := ConfiguredBinary(); configured {
		return binary, err
	}
	return Ensure()
}

// ConfiguredBinary is the shared explicit-engine door for capability discovery
// and execution. A missing configured file must never fall through to PATH or
// the embedded copy, and a relative file must name that file at execution too.
func ConfiguredBinary() (binary string, configured bool, err error) {
	path := strings.TrimSpace(env.Get(BinaryEnvVar))
	if path == "" {
		return "", false, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", true, err
	}
	if info.IsDir() {
		return "", true, fmt.Errorf("%s names a directory: %s", BinaryEnvVar, path)
	}
	binary, err = filepath.Abs(path)
	return binary, true, err
}

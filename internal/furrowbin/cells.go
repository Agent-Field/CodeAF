package furrowbin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/env"
	"github.com/Agent-Field/codeaf/internal/home"
)

const CellsUnavailable = "moving chats needs a newer furrow engine than this build carries"

const BinaryEnvVar = "CODEAF_FURROW"

var cellsAvailable = sync.OnceValue(func() bool {
	binary, err := OwnedBinary()
	return err == nil && probeCellsRemembered(binary)
})

// CellsAvailable checks the configured or embedded engine once per process.
// Version strings cannot answer this: the first source engine with these verbs
// still called itself 0.1.0. No PATH fallback may substitute another engine.
func CellsAvailable() bool { return cellsAvailable() }

// cellsProbeTimeout bounds the whole probe, however many questions it asks.
const cellsProbeTimeout = 5 * time.Second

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
// daemon or send data.
//
// THE QUESTIONS ARE ASKED AT ONCE, NOT ONE AFTER THE OTHER. There are eleven
// and none depends on another's answer, so they used to cost eleven process
// starts in a row in front of the desktop engine's hello (the pairing words in
// it are the reason the answer is wanted there): about 15 ms of the 65 on a
// quiet Linux machine, and several times that where starting a program is
// slower. The verdict is the same conjunction it always was: every question
// must pass, and the first failure ends the rest.
func probeCells(binary string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), cellsProbeTimeout)
	defer cancel()
	// A shared store without named heads would put different chats on the
	// same timeline. Capture tokens and explicit sync are also required so an
	// older engine cannot expose an unscreened or non-durable move (C9/U1/U2/C12).
	checks := []func() bool{
		func() bool {
			root, err := exec.CommandContext(ctx, binary, "--help").Output() //codeaf:plumbing checks timeline routing without opening a workspace.
			return err == nil && strings.Contains(string(root), cellsRootFlag)
		},
		func() bool {
			help, err := exec.CommandContext(ctx, binary, "hook", "turn-end", "--help").Output() //codeaf:plumbing checks changed-path sealing without opening a workspace
			if err != nil {
				return false
			}
			for _, flag := range cellsTurnEndFlags {
				if !strings.Contains(string(help), flag) {
					return false
				}
			}
			return true
		},
	}
	for _, verb := range cellsVerbs {
		checks = append(checks, func() bool {
			return exec.CommandContext(ctx, binary, verb, "--help").Run() == nil //codeaf:plumbing checks the engine's read-only capability contract
		})
	}
	var wg sync.WaitGroup
	var failed atomic.Bool
	for _, check := range checks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !check() {
				failed.Store(true)
				cancel()
			}
		}()
	}
	wg.Wait()
	return !failed.Load()
}

// cellsContract names what [probeCells] asks, so that a build which asks for
// more or something else cannot trust an answer given to the old questions. The
// leading word is for a change to how the answers are judged rather than to
// what is asked; bump it then.
func cellsContract() string {
	return "cells-contract-1|" + cellsRootFlag + "|" + strings.Join(cellsVerbs, ",") + "|" + strings.Join(cellsTurnEndFlags, ",")
}

// probeCellsRemembered is [probeCells] with a memory across processes: THE
// ANSWER IS A FACT ABOUT THE ENGINE'S BYTES, and every codeaf that starts on
// this home (the desktop engine, the clock that runs automations, each engine a
// window launches) used to ask it again. A yes is written beside the engine and
// believed while that engine is the same file: same path, size and
// modification time, under the same questions. A NO IS NEVER REMEMBERED, because
// it may be a timeout or a busy machine rather than a missing verb, and a
// remembered no would take moving chats away until somebody found the file. An
// unreadable or unwritable memory is just no memory.
func probeCellsRemembered(binary string) bool {
	stamp, ok := cellsStamp(binary)
	if ok && cellsRemembered(stamp) {
		return true
	}
	if !probeCells(binary) {
		return false
	}
	if ok {
		cellsRemember(stamp)
	}
	return true
}

// cellsStamp is the engine's identity for the memory: where it is, how big and
// when it was last written, plus the questions asked of it.
func cellsStamp(binary string) (string, bool) {
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%s", binary, info.Size(), info.ModTime().UnixNano(), cellsContract())))
	return hex.EncodeToString(sum[:]), true
}

// cellsMemoryPath is the one file a yes is kept in. It is named for the stamp,
// so an engine that changes leaves its old file unread rather than overwritten,
// and a state root shared by two builds keeps one file per engine.
func cellsMemoryPath(stamp string) string {
	return home.Join("bin", "cells-"+stamp[:24]+".ok")
}

func cellsRemembered(stamp string) bool {
	body, err := os.ReadFile(cellsMemoryPath(stamp))
	return err == nil && string(body) == stamp
}

// cellsRemember writes the yes through a temporary file and a rename, as the
// engine's own extraction does, so two processes answering at once leave one
// whole file and nobody reads half of one.
func cellsRemember(stamp string) {
	path := cellsMemoryPath(stamp)
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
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

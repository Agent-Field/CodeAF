package cellstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/cell"
	"github.com/Agent-Field/codeaf/internal/home"
	"github.com/Agent-Field/codeaf/internal/taskcopy"
)

// dataDirEnv names where the engine keeps its store and catalog. One directory
// per home shares content-addressed objects between chats.
const dataDirEnv = "FURROW_DATA_DIR"

// maxChangedArgs bounds the changed-path list passed on the command line. A
// longer list is not sent: the engine then walks the tree, which its stat cache
// keeps cheap, and that is always correct.
const maxChangedArgs = 512

// Runner runs one program and returns its stdout. Engine spawns through it so
// tests can count and fake spawns.
type Runner func(ctx context.Context, dir string, env []string, argv ...string) ([]byte, error)

// Engine captures through the home's long-lived engine daemon.
type Engine struct {
	// Binary is the engine program; empty means the configured or embedded
	// engine, checked to be able to seal (see sealingEngine).
	Binary string
	// DataRoot holds the shared engine store and private cell directories; empty means the state root.
	DataRoot string
	// Workspace, when set, is the tree the engine seals: the folder the tools
	// work in, which is not the cell's own. The cell's .cell/ directory is then
	// composed in as the tree's .cell/ entry and nothing is written into the
	// workspace. Empty seals the cell's folder itself.
	Workspace string
	// WorkspaceOf, when set, names the tree per cell and wins over Workspace.
	// The take side needs it: one engine serves every chat a device continues,
	// and each chat works in its own folder.
	WorkspaceOf func(c cell.Cell) string
	Identity    Identity
	// Compose, when set, adds files to the cell's .cell/ directory just before
	// each seal captures it. Nil adds none.
	Compose Composer
	// Guard screens the tree for secrets before each seal (law L3); its zero
	// value is the working guard.
	Guard Guard
	// Run runs the engine program for the spawn transport; setting it means
	// every verb spawns, and the caller sees each spawn.
	Run Runner
	// Transport carries the engine's verbs; nil means transportFor's choice.
	Transport Transport
	Now       func() time.Time
	pipeline  bool
	warm      bool
}

var _ Store = Engine{}

// Composer adds what a seal must carry that lives outside the sealed tree, such
// as the task working copies under the session folder's trees/. It writes into
// the cell's own .cell/ directory, which the engine captures with the tree.
type Composer interface {
	Compose(c cell.Cell) error
}

// Composers is several Composers run in order; the first that fails stops the
// seal, since a seal missing one of its carried parts is not the chat.
type Composers []Composer

// Compose implements Composer.
func (cs Composers) Compose(c cell.Cell) error {
	for _, one := range cs {
		if err := one.Compose(c); err != nil {
			return err
		}
	}
	return nil
}

// ComposeWorkspace supplies the current source project to carriers that need
// its baseline. Other carriers retain their ordinary Compose contract.
func (cs Composers) ComposeWorkspace(c cell.Cell, workspace string) error {
	for _, one := range cs {
		var err error
		if scoped, ok := one.(interface{ ComposeWorkspace(cell.Cell, string) error }); ok {
			err = scoped.ComposeWorkspace(c, workspace)
		} else {
			err = one.Compose(c)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// LocalDir holds only this cell's private WAL, overlays and transport scratch.
// An older engine store there stays in place for compatibility (D1).
func (e Engine) LocalDir(c cell.Cell) string { return filepath.Join(e.Root(), c.ID) }

// Root holds the shared engine store beside each cell's private state.
func (e Engine) Root() string {
	if e.DataRoot == "" {
		return home.Join("v3", "stores")
	}
	return e.DataRoot
}

// Prepare screens the initial folder without adding an empty turn to its history.
// The first actual seal still obtains its own fresh capture scope.
func (e Engine) Prepare(ctx context.Context, c cell.Cell) error {
	if err := cell.WaitWorkspace(ctx, c.Root, e.tree(c)); err != nil {
		return err
	}
	return e.screenCapture(ctx, c)
}

// Seal implements Store: compose the harness-owned files, snapshot the folder,
// record the turn.
func (e Engine) Seal(ctx context.Context, c cell.Cell, info TurnInfo) (Sealed, error) {
	if err := cell.WaitWorkspace(ctx, c.Root, e.tree(c)); err != nil {
		return Sealed{}, fmt.Errorf("seal: %w", err)
	}
	if err := e.workspaceThere(c); err != nil {
		return Sealed{}, fmt.Errorf("seal: %w", err)
	}
	head, err := Head(c)
	if err != nil {
		return Sealed{}, fmt.Errorf("seal: read head: %w", err)
	}
	at := e.now()
	receipt := newReceipt(info, transcriptRange(c, head), at)
	raw, rid, err := receipt.encode()
	if err != nil {
		return Sealed{}, fmt.Errorf("seal: encode receipt: %w", err)
	}
	if err := e.markOwnFolder(c); err != nil {
		return Sealed{}, fmt.Errorf("seal: compose: %w", err)
	}
	release, err := taskcopy.LockWorkspaceCheckpoint(ctx, c)
	if err != nil {
		return Sealed{}, fmt.Errorf("seal: workspace checkpoint: %w", err)
	}
	defer release()
	if err := e.compose(c, raw, rid, info); err != nil {
		return Sealed{}, fmt.Errorf("seal: compose: %w", err)
	}
	// THE FOLDER'S FILES ARE STAMPED ONCE, BEFORE ANYTHING IS READ. The same walk
	// widens what the turn's tool calls promised changed (an edit made in place
	// outside them moves no folder's time) and becomes the stat index this seal
	// leaves, so no file edited after the seal can be vouched for (stampscan.go).
	tree := canonicalTree(e.tree(c))
	stamps, stamped := stampTree(tree)
	hinted := e.widenByStamps(c, head, tree, stamps, stamped, info.Changed)
	snapshot, err := e.plannedSnapshot(ctx, c, rid, hinted, info.Calls)
	if err != nil {
		return Sealed{}, err
	}
	changed, err := noteIgnored(c, snapshot.Ignored)
	if err != nil {
		return Sealed{}, err
	}
	if changed {
		snapshot, err = e.plannedSnapshot(ctx, c, rid, []string{}, info.Calls)
		if err != nil {
			return Sealed{}, err
		}
	}
	turn := newTurn(snapshot.Snapshot, parentOf(head), at, info, rid, e.identity())
	if err := appendTurn(c, turn); err != nil {
		return Sealed{}, fmt.Errorf("seal: record turn: %w", err)
	}
	if stamped {
		e.recordSealedStamps(c, snapshot.Snapshot, tree, stamps)
	} else {
		e.recordMaterializedStat(c, snapshot.Snapshot)
	}
	return Sealed{Turn: turn, Receipt: receipt}, nil
}

func parentOf(head *Sealed) string {
	if head == nil {
		return ""
	}
	return head.Turn.ID
}

func (e Engine) now() time.Time {
	if e.Now == nil {
		return time.Now()
	}
	return e.Now()
}

func (e Engine) identity() Identity {
	id := e.Identity
	if id.Device == "" {
		id.Device = zeroDevice
	}
	return id
}

// snapshot takes one snapshot of the folder through the engine's turn-end
// seal, which attaches a folder it has not seen and seals it in one verb with
// the agent-run trigger. The label carries the receipt id, which is what ties
// a snapshot to its receipt until the engine has a receipt field of its own.
func (e Engine) snapshot(ctx context.Context, c cell.Cell, receipt string, changed []string) (string, error) {
	reply, err := e.snapshotReply(ctx, c, receipt, changed)
	return reply.Snapshot, err
}

type captureReply struct {
	Snapshot string        `json:"snapshot"`
	Ignored  *ignoredPaths `json:"ignored"`
}

func (e Engine) snapshotReply(ctx context.Context, c cell.Cell, receipt string, changed []string) (captureReply, error) {
	return e.plannedSnapshot(ctx, c, receipt, changed, nil)
}

// changedPaths is the paths the engine should visit instead of walking the
// folder, or nil when the caller does not know or the list is too long to
// send. The seal's own writes under the state directory always count as
// changed.
func changedPaths(changed []string) []string {
	if changed == nil || len(changed) > maxChangedArgs {
		return nil
	}
	return append([]string{cell.StateDir}, changed...)
}

// tree is the folder the engine seals and restores.
func (e Engine) tree(c cell.Cell) string {
	if w := e.workspace(c); w != "" {
		return canonicalTree(w)
	}
	return canonicalTree(c.Root)
}

// workspaceThere is [ErrWorkspaceGone] naming c's folder when it is no longer
// there, and nil for a folder that is there or a chat that seals its own.
func (e Engine) workspaceThere(c cell.Cell) error {
	w := e.workspace(c)
	if w == "" {
		return nil
	}
	if _, err := os.Lstat(w); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrWorkspaceGone, w)
	}
	return nil
}

// workspace is the folder the tools of c work in, "" when c's own folder is
// what is sealed. A folder that holds the home folder is never sealed (see
// [holdsHome]): its chat seals its own folder, so the conversation is kept and
// the folder's files are not.
func (e Engine) workspace(c cell.Cell) string {
	w := e.named(c)
	if w != "" && (holdsHome(w) || ForeignFolder(c.Root, w)) {
		return ""
	}
	return w
}

// named is the workspace the caller names for c, before the rules above.
func (e Engine) named(c cell.Cell) string {
	if e.WorkspaceOf != nil {
		return e.WorkspaceOf(c)
	}
	return e.Workspace
}

// OwnFolderPath marks a chat that has sealed only its own folder because the
// folder it was opened in held a home folder. It lives in the cell's .cell/
// directory, so it travels with every snapshot and arrives wherever the chat
// is continued.
const OwnFolderPath = cell.StateDir + "/own-folder"

// ForeignFolder reports whether workspace is a folder the chat at root must
// never be sealed or restored in here: the chat carries only its own folder
// (OwnFolderPath), and workspace is outside that folder and holds no home
// folder here. A folder that holds this machine's home is the chat's working
// folder as on the machine it came from: its tools run there, and only its
// files are never sealed.
//
// THE RECEIVER CANNOT JUDGE THE SENDER'S HOME. A path that was somebody's home
// on the machine that sealed the chat can be an ordinary folder here, holding
// files the snapshot never had, and restoring the chat's own folder over it
// would replace them. [holdsHome] answers for this machine's home; the mark
// answers for the machine the chat came from. A workspace inside the chat's
// own folder (an owned work/) is still the chat's.
func ForeignFolder(root, workspace string) bool {
	if workspace == "" || holdsHome(workspace) {
		return false
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(OwnFolderPath))); err != nil {
		return false
	}
	rel, err := filepath.Rel(canonicalTree(root), canonicalTree(workspace))
	return err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// markOwnFolder records, before a seal composes the cell, that this chat's
// folder holds a home folder and so only the chat's own folder is sealed.
func (e Engine) markOwnFolder(c cell.Cell) error {
	if w := e.named(c); w == "" || !holdsHome(w) {
		return nil
	}
	path := rel(c, OwnFolderPath)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := writeFile(path, []byte("this chat saves its own folder, never the folder it was opened in\n")); err != nil {
		return err
	}
	commits.mark(c.Root, path, true)
	return nil
}

// holdsHome reports whether dir is the home folder, a folder above it, or a
// filesystem root: the places a person opens a general chat, which are not a
// project and whose files are everything they own.
//
// THE CODEAF HOME COUNTS AS A HOME FOLDER TOO, with every folder above it. It
// is codeaf's own state — the graph database, the factory's clones, the key
// vault this very guard writes into — and never anybody's project. A desk
// whose factory named it as its jobs' folder had twenty-three chats sweep it
// on every save, and the vault they fed grew to gigabytes. A chat opened there
// keeps its conversation and its own folder, exactly as a chat opened in the
// person's home does; a folder INSIDE the codeaf home (a factory job's own
// checkout) is a project like any other and is still saved.
//
// IT IS DECIDED BY WHERE THE FOLDER IS, NEVER BY WHAT IS IN IT. Counting files
// or bytes to find a folder too big to save is itself the walk this rule
// exists to avoid, and a cap would draw its line through somebody's real
// project. A folder that holds the home folder needs no look inside: a home of
// 2.5 GB took a capture that never finished inside SealWithin, and every try
// left its whole plan on disk. Every caller that seals, rewinds or takes a chat
// goes through [Engine.workspace], so all of them agree on the tree.
func holdsHome(dir string) bool {
	tree := canonicalTree(dir)
	if filepath.Dir(tree) == tree {
		return true
	}
	return holdsCodeafHome(dir) || holdsUserHome(tree)
}

// holdsUserHome reports whether tree, already canonical, is the person's own
// home folder or a folder above it.
func holdsUserHome(tree string) bool {
	house, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(house) == "" {
		login, err := user.Current()
		if err != nil || strings.TrimSpace(login.HomeDir) == "" {
			return false
		}
		house = login.HomeDir
	}
	return treeHolds(tree, house)
}

// holdsCodeafHome reports whether dir is the codeaf home or a folder above it
// (see [holdsHome]). A seat says a sentence of its own for it, because "your
// home folder" would name the wrong folder.
func holdsCodeafHome(dir string) bool {
	state := strings.TrimSpace(home.Dir())
	return state != "" && treeHolds(canonicalTree(dir), state)
}

// treeHolds reports whether tree, already canonical, is target or a folder
// above it.
func treeHolds(tree, target string) bool {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	// Resolving a symlinked home must not discard its original ancestors.
	for _, start := range []string{absolute, canonicalTree(absolute)} {
		for dir := start; ; dir = filepath.Dir(dir) {
			ancestor := canonicalTree(dir)
			if tree == ancestor || (runtime.GOOS == "windows" && strings.EqualFold(tree, ancestor)) {
				return true
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return false
}

// policyDir is where the harness keeps its exclusions: the cell's directory
// that is composed into a workspace, or the cell's own folder when that is
// what is sealed. The engine reads a .furrowpolicy from either.
func (e Engine) policyDir(c cell.Cell) string {
	if e.workspace(c) == "" {
		return canonicalTree(c.Root)
	}
	return stateDir(c)
}

// HasComposedCellDir reports whether c uses a separate composed .cell/
// directory rather than sealing c.Root itself (as a home-folder chat does).
func (e Engine) HasComposedCellDir(c cell.Cell) bool {
	return e.cellDir(c) != ""
}

// cellDir is the cell's private .cell/ directory when it is composed into a
// tree that is not the cell's own folder, and empty otherwise.
func (e Engine) cellDir(c cell.Cell) string {
	if e.workspace(c) == "" {
		return ""
	}
	return composedPath(stateDir(c))
}

// cellDirArg names the directory the engine composes in as, and restores, the
// tree's .cell/ entry.
func cellDirArg(dir string) []string { return []string{"--cell-dir", dir} }

// stateDir is the cell's own .cell/ directory.
func stateDir(c cell.Cell) string { return filepath.Join(c.Root, cell.StateDir) }

// do runs one engine verb on the cell's folder against the cell's store, with
// cellDir composed in as the tree's .cell/ entry.
func (e Engine) do(ctx context.Context, c cell.Cell, cellDir string, op Op) ([]byte, error) {
	target := e.target(c)
	target.CellDir = cellDir
	if err := e.bindTarget(ctx, c, target); err != nil {
		return nil, err
	}
	return e.transport().Do(ctx, target, op)
}

func (e Engine) transport() Transport {
	if e.Transport != nil {
		return e.Transport
	}
	return transportFor(e.Binary, e.Run)
}

func parseSnapshot(out []byte) (string, error) {
	var doc struct {
		Snapshot string `json:"snapshot"`
	}
	if err := json.Unmarshal(out, &doc); err != nil || doc.Snapshot == "" {
		return "", fmt.Errorf("seal: engine answered %q, not a snapshot id", bytes.TrimSpace(out))
	}
	return doc.Snapshot, nil
}

// StoreDir shares objects for new chats, while an existing per-cell store keeps
// its original folder and path-based workspace identity. WAL creation alone must
// never select the legacy layout (D1).
func (e Engine) StoreDir(c cell.Cell) string {
	local := e.LocalDir(c)
	if _, err := os.Stat(filepath.Join(local, "store-v1")); err == nil {
		return local
	}
	return filepath.Join(e.Root(), "shared")
}

func (e Engine) target(c cell.Cell) Target {
	dir := e.StoreDir(c)
	timeline := c.ID
	if dir == e.LocalDir(c) {
		timeline = ""
	}
	return Target{Tree: canonicalTree(e.tree(c)), DataDir: dir, CellDir: e.cellDir(c), Timeline: timeline}
}

// canonicalTree is the physical spelling of tree, so one folder is one tree
// whichever spelling named it: macOS reaches /tmp and /var through links, and a
// home or project folder can sit under a linked folder too.
//
// A tree that does not exist yet still resolves its ancestors. Its longest
// existing ancestor is resolved and the missing rest is kept as written. Were
// the spelled path returned instead, the same folder would change spelling the
// moment it was created: a binding recorded before creation would read as
// another folder after it, and a chat's own absent work/ would compare as
// outside the chat's resolved folder. Only components that are truly absent
// are kept as written; a link whose target is missing is not a missing folder,
// so a path through one keeps its absolute spelling, as does any other failure.
func canonicalTree(tree string) string {
	absolute, err := filepath.Abs(tree)
	if err != nil {
		return filepath.Clean(tree)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err == nil {
		return resolved
	}
	if !errors.Is(err, os.ErrNotExist) {
		return absolute
	}
	existing, missing := absolute, []string(nil)
	for {
		_, err := os.Lstat(existing)
		if err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if !errors.Is(err, os.ErrNotExist) || parent == existing {
			return absolute
		}
		missing = append(missing, filepath.Base(existing))
		existing = parent
	}
	if len(missing) == 0 {
		return absolute
	}
	resolved, err = filepath.EvalSymlinks(existing)
	if err != nil {
		return absolute
	}
	// On Windows, probing a child of a regular file can report ErrNotExist.
	// Only a directory can be the existing ancestor of the missing suffix.
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return absolute
	}
	slices.Reverse(missing)
	return filepath.Join(append([]string{resolved}, missing...)...)
}

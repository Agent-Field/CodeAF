// place.go is the one answer to "where does this conversation keep things".
//
// A v3 session is a FOLDER: the transcript, the
// working state, the task checkpoint, the node journals, the droppings, the
// worktrees and — for an owned session — the workspace itself all live inside
// one directory, so deleting a session is removing one folder and exporting
// one is zipping one. Every path below starts as arithmetic on [Place.Dir];
// only [Place.Trees] resolves that spelling against the disk, because git
// records worktree paths after resolving symlinks. The other disk access here
// is [Meta]'s load and save, because where things live and what lives there are
// one decision made in one file.
//
// The zero Place is the LEGACY layout: every method on it answers "", and a
// caller holding one keeps deriving sidecar paths the flat way. That is what
// lets the new layout land seam-first without a flag day.
package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Agent-Field/codeaf/internal/fsreplace"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/buildinfo"
	"github.com/Agent-Field/codeaf/internal/cell"
)

// The names inside a session folder. They are constants and not configuration:
// a folder a person can read is a folder whose parts always have the same
// names.
const (
	placeTranscript = "transcript.jsonl"
	placeState      = "state.json"
	placeCard       = "card.json"
	placeTasks      = "tasks.json"
	placeMeta       = "meta.json"
	// The identity lock deliberately has no .json or .jsonl suffix: Recent in
	// peek.go admits only transcript-shaped .jsonl files, and sweep.go descends
	// only into directories, so neither conversation scan can mistake it for a
	// conversation or a thing to reap.
	placeMetaLock = "meta.lock"
	// MetaLockName is the empty lock file kept beside conversation metadata.
	MetaLockName      = placeMetaLock
	placeNodeJournals = "tasks"
	placeLogs         = "logs"
	placeTrees        = cell.TreesDir
	placeWork         = "work"
	placeArtifacts    = "artifacts"
	// placeTeamCursors is how far into each of its teams' Traffic this
	// conversation has read (team.go). It is .json, so neither conversation
	// scan can take it for a transcript.
	placeTeamCursors = "team.json"
)

// Place names every location one v3 session may touch on disk.
type Place struct {
	// Dir is the session folder. Empty is the legacy flat layout, and every
	// path method on such a Place answers "".
	Dir string
	// Workspace is the tools root: the borrowed project root, or [Place.Work]
	// when the session owns its workspace. It is recorded here as well as in
	// meta.json because the running process asks constantly and the file is
	// for the next process.
	Workspace string
	// Owned marks a session whose workspace is its own work/ directory —
	// opened outside any project, with nothing borrowed and nothing littered.
	Owned bool
}

// join answers a child of the session folder, or "" on the legacy zero Place.
func (p Place) join(parts ...string) string {
	if strings.TrimSpace(p.Dir) == "" {
		return ""
	}
	return filepath.Join(append([]string{p.Dir}, parts...)...)
}

// truth answers a truth file of the session folder: at the top in the legacy
// layout, inside .cell/ in the cell layout, or "" on the legacy zero Place.
func (p Place) truth(name string) string {
	if strings.TrimSpace(p.Dir) == "" {
		return ""
	}
	return truthPath(p.Dir, name)
}

// canonicalPath gives every repository and worktree path one spelling.
//
// GIT RECORDS THE RESOLVED SPELLING. On macOS, for example, a directory made
// beneath /var is reported beneath /private/var. Keeping the unresolved
// spelling in a task checkpoint or deriving a lock from it would make one
// directory look like two different places.
//
// A worktree path usually does not exist when it is first chosen. In that case
// the nearest existing parent is resolved and the missing suffix is put back,
// so the spelling is already stable before mkdir or `git worktree add`.
// Failures other than absence keep the cleaned path: canonicalization must not
// turn a path that may still be usable into an empty answer.
func canonicalPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = filepath.Clean(path)
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return path
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(canonicalPath(parent), filepath.Base(path))
}

// ID is the session's id, which is the folder's own name — the same 16-hex id
// the transcript header carries and [Meta.ID] records. It is arithmetic on
// [Place.Dir] like every other method here: the name IS the identity, so a
// caller holding a folder never has to open a file to learn which session it
// is. The legacy zero Place answers "".
func (p Place) ID() string {
	if strings.TrimSpace(p.Dir) == "" {
		return ""
	}
	return filepath.Base(p.Dir)
}

// Transcript is the journal, and the flock that guards the session lives on it.
func (p Place) Transcript() string {
	if strings.TrimSpace(p.Dir) == "" {
		return ""
	}
	return layoutOf(p.Dir).transcript(p.Dir)
}

// State is the BPE working-state file (Decision 22).
func (p Place) State() string { return p.truth(placeState) }

// Card is the state card: what the work is FOR and where it stands, maintained
// by the post-turn extractor and rendered into every system prompt (card.go).
// It sits beside state.json rather than inside it because the two are written
// by different hands — the model's own `track`/`commit` tools fill state.json,
// nobody's tool fills this — and a file one of them corrupted would cost the
// other its record.
func (p Place) Card() string { return p.join(placeCard) }

// Tasks is the live graph checkpoint (Decision 19).
func (p Place) Tasks() string { return p.truth(placeTasks) }

// MetaPath is the identity file a picker reads without opening the journal.
func (p Place) MetaPath() string { return p.join(placeMeta) }

// NodeJournals is where task nodes and their audits keep their transcripts —
// beside the conversation that commissioned them, not in a parallel tree. They
// are truth, so in the cell layout they sit inside .cell/ and travel with it.
func (p Place) NodeJournals() string { return p.truth(placeNodeJournals) }

// Logs holds the droppings — job logs and stubbed tool results. Everything in it is
// re-creatable and carries the sweep's 7-day TTL; nothing in it is a
// deliverable.
func (p Place) Logs() string { return p.join(placeLogs) }

// Artifacts holds deliverables that have no natural home in the workspace —
// a generated image in a borrowed session lands here rather than littering
// the person's repo. It is truth, so in the cell layout it sits inside .cell/
// and travels with the chat; its ledger ([Place.ArtifactLedger]) is how the
// files are found again on any machine. An owned session's deliverables land
// in work/ instead; this directory is the borrowed session's answer.
func (p Place) Artifacts() string { return p.truth(placeArtifacts) }

// Trees holds the git worktrees, one per running node. Session deletion runs
// git worktree remove/prune against [Meta.Workspace] BEFORE this directory
// goes, or the repository is left holding registrations for paths that are
// gone. It uses the same canonical spelling git records even before trees/
// itself exists, so creation, checkpoints and later unregistering all name one
// directory.
func (p Place) Trees() string { return canonicalPath(p.join(placeTrees)) }

// Work is the owned session's workspace, and "" for a borrowed one: a
// borrowed session has no work/ at all, which is itself the record of which
// kind it was.
func (p Place) Work() string {
	if !p.Owned {
		return ""
	}
	return p.join(placeWork)
}

// OwnsFolder reports whether workspace is the work/ folder of a session folder
// on this machine. A chat that arrives from another machine whose project is not
// here works in such a folder while its record still calls it borrowed: the
// record travels between machines, so it cannot say "owned" without being wrong
// on the machine the project is on. The folder itself is the fact that holds
// here, and a surface that names places asks it of the folder.
func OwnsFolder(workspace string) bool {
	workspace = filepath.Clean(strings.TrimSpace(workspace))
	if filepath.Base(workspace) != placeWork {
		return false
	}
	_, err := os.Stat(filepath.Join(filepath.Dir(workspace), placeMeta))
	return err == nil
}

// OriginOf is the project folder the chat working in workspace was left in on
// another machine, and "" when the folder is not a chat's own or none is known.
func OriginOf(workspace string) string {
	if !OwnsFolder(workspace) {
		return ""
	}
	m, _ := LoadMeta(filepath.Dir(filepath.Clean(strings.TrimSpace(workspace))))
	return m.Origin
}

// TitleOf is the name of the chat whose own folder workspace is.
func TitleOf(workspace string) string {
	m, _ := LoadMeta(filepath.Dir(filepath.Clean(strings.TrimSpace(workspace))))
	return strings.TrimSpace(m.Title)
}

// Meta is one session's identity, written where a picker can read it without
// parsing a journal. It is a citation, not a copy: every conversation fact in
// it is recoverable from the transcript, while Build names the codeaf that
// wrote the citation. A session whose meta.json is missing or corrupt is a
// session with a blank row, never a session that will not open.
type Meta struct {
	AutomaticModels *bool          `json:"automaticModels,omitempty"`
	ModelIdentity   *ModelIdentity `json:"modelIdentity,omitempty"`
	// ID is the session's id — the same 16-hex id the transcript header
	// carries, and the folder's name.
	ID string `json:"id"`
	// ChatURI is stable conversation identity carried in the sealed truth.
	ChatURI string `json:"chat_uri,omitempty"`
	// AgentIdentity is the agent's DID (agent_identity.go): written with the
	// conversation's first identity write after it opens, and never replaced.
	// It is bound to ID, so a copy or branch that takes a new id mints its own.
	AgentIdentity   *AgentIdentity   `json:"agent_identity,omitempty"`
	WorkspacePolicy *WorkspacePolicy `json:"workspace_policy,omitempty"`
	// Title is what a picker row says. Empty until something names the
	// session; an empty title marks a session the launch groom may reuse.
	Title string `json:"title,omitempty"`
	// LiteralName distinguishes a rule's or a person's exact name from a
	// generated label, which is healed on read and this is not.
	LiteralName bool   `json:"literalName,omitempty"`
	ShortTitle  string `json:"shortTitle,omitempty"` // Deprecated: accepted for old records; never used as a name.
	// Workspace is the REAL workspace path — the resolved git root for a
	// borrowed session, the work/ directory for an owned one. The encoded
	// bucket directory above the session folder is derived from it and is
	// NOT an identity; this field is.
	Workspace string `json:"workspace"`
	// Origin is the project folder a chat that moved here was left in on the
	// machine it came from, when that folder is not on this one. It is this
	// machine's own note, never sealed, so it cannot follow the chat back.
	Origin string `json:"origin,omitempty"`
	// FromDevice and FromWorkspace describe this arrival, including a take-back
	// into the original project. They stay outside the sealed truth because
	// the next computer must record its own arrival.
	FromDevice    string `json:"fromDevice,omitempty"`
	FromWorkspace string `json:"fromWorkspace,omitempty"`
	// LaunchDir is where the person actually stood when the session opened —
	// the repo subdirectory, or the temp dir whose presence marks the session
	// as sweepable litter.
	LaunchDir string `json:"launchDir,omitempty"`
	// Owned marks a session that owns its workspace (work/).
	Owned bool `json:"owned,omitempty"`
	// Model is the conversation's model at last save, for the picker row.
	Model string `json:"model,omitempty"`
	// ModelProvider identifies the selected model's service even before its
	// first call, when execution history cannot identify a custom alias.
	ModelProvider string `json:"modelProvider,omitempty"`
	// Build names the codeaf that most recently wrote this identity.
	Build string `json:"build,omitempty"`
	// Effort is the rung on the effort ladder this conversation was set to —
	// how hard its turns ask the model to think (internal/effort). Empty is
	// "nobody set one for this conversation", which is every session until
	// somebody dials it, and it means the rung below decides instead: the work,
	// the role, or the install's own `effort` row.
	//
	// IT IS HERE SO A DIAL SURVIVES A RESTART. The rung was a live field on the
	// agent and only that, which made it the same defect the Model row above was
	// written to fix: a person set it, worked in it, closed the terminal, and
	// came back to a conversation that had quietly forgotten.
	Effort string `json:"effort,omitempty"`
	// Approval is the posture this conversation set on its own tool gate —
	// ask, guardian, allow, deny, or auto for "the settings rows decide"
	// (approvalposture.go). Empty is "nobody moved it here", which is every
	// session until somebody does, and it is here for the reason Effort is:
	// a gate a person opened from inside a conversation must be open when they
	// come back to it.
	Approval string `json:"approval,omitempty"`
	// Scope is conversation when the model is told only about its own work.
	// Project or absence keeps the project's reading of other conversations' work.
	Scope string `json:"scope,omitempty"`
	// Workstream names the workstream this conversation belongs to: its Afi or
	// one of its chats (workstream_mark.go). What it makes goes to that
	// workstream's Files, so it is never captured into the Library and has no
	// app-wide `automation` verb. Absent is an ordinary conversation.
	Workstream string `json:"workstream,omitempty"`
	// MinimalContext permanently excludes this conversation from Library capture.
	MinimalContext bool `json:"minimal_context,omitempty"`
	// Created is when the session was minted.
	Created time.Time `json:"created"`
	// LastUserAt is when the PERSON last said something. Resume order is on
	// this and deliberately not on file mtime: a background write touching a
	// file is not a person returning to a conversation
	// (internal/store/session_rooms.go holds the original of this law).
	LastUserAt time.Time `json:"lastUserAt,omitempty"`
	// LastReplyAt is when the conversation last FINISHED SPEAKING TO THE
	// PERSON: a turn that sealed on an answer, a harness run's report among
	// them. A turn that ended on tool steps or thinking alone does not move it.
	// It is stamped beside the spend at the seal (placemeta.go's
	// [Agent.stampSealed]) so a surface can say "something new here" without
	// opening the journal. Zero is a conversation that has not answered since
	// the field arrived.
	LastReplyAt time.Time `json:"lastReplyAt,omitempty"`
	// SpentUSD and Tokens are WHAT THE TALKING HAS COST — this conversation's
	// own running total, every turn and every auxiliary call beside it, as
	// [Usage] holds it while the session is open.
	//
	// THEY ARE HERE SO THAT A READER CAN ANSWER WITHOUT OPENING THE JOURNAL.
	// The transcript's usage lines are the record and stay the record; a
	// session's price is recoverable from them and nothing else. But a surface
	// asking about every conversation on the machine (world.go) reads a folder,
	// a meta.json and a presence file per session and must not grow a transcript
	// scan per row — so the running total is stamped here at the end of every
	// turn and after a late receipt (placemeta.go's [Agent.stampSpend]) and read
	// from here.
	//
	// Zero is "nobody has said", exactly as an absent Title is, and every
	// surface draws nothing for it rather than $0.00 (the emptiness law).
	// Tokens is input plus output as ONE sum, which is the spelling
	// [TaskIndexEntry.Tokens] already uses for the same fact about a task.
	SpentUSD float64 `json:"spentUsd,omitempty"`
	Tokens   int     `json:"tokens,omitempty"`
	// Places is the set of folders THIS CONVERSATION IS ABOUT beyond the one it
	// is standing in — named by the person, or kept from a ground the work
	// resolved (places.go). It is here for the reason Effort is: a set that
	// lived only on the running agent would be a conversation that forgot every
	// folder it was about the moment the terminal closed, and the whole value of
	// it is that nobody is asked the same question twice.
	//
	// AN ABSENT FIELD IS A CONVERSATION WITH NO REFERRED PLACES, which is every
	// conversation written before this existed and every one that has not
	// accrued one yet. Like everything else in this file it is a citation: what
	// the conversation touched is in the transcript, and this is the answer
	// already worked out from it.
	Places []PlaceRef `json:"places,omitempty"`
	// Trees is the working copies this conversation holds of those folders, and
	// what has been written into each that the folder itself does not have yet
	// (standingtree.go).
	//
	// IT IS THE ONE THING IN THIS FILE THAT IS NOT A CITATION. Everything else
	// here is recoverable by looking again — the workspace, the model, what the
	// talking cost. Unlanded work is recoverable from nowhere, so this is
	// written the moment it changes and read back at open, and a conversation
	// closed with changes waiting comes back still holding them.
	//
	// An absent field is a conversation that has written nothing outside the
	// folder it stands in, which is every conversation until one does.
	Trees []StandingTree `json:"trees,omitempty"`
	// Archived marks a conversation somebody PUT AWAY from home's resting
	// list: it leaves its project's block and gathers under home's one folded
	// archive line, reachable there and still found by search. It is the
	// person's own act (home's `e`) and its own undoing — nothing automatic
	// ever sets or clears it, and nothing else about the session changes.
	Archived bool `json:"archived,omitempty"`
	// ArchivedTasks hides individual task rows without changing their execution
	// or putting away the conversation that owns them. IDs are local to this session.
	ArchivedTasks map[string]bool `json:"archivedTasks,omitempty"`
}

// LoadMeta reads a session folder's identity. A missing file, an unparsable
// file, or a file with no id answers a zero Meta and no error — see [Meta] —
// and only an I/O failure that is not absence is worth reporting.
func LoadMeta(dir string) (Meta, error) { return LoadMetaIn(dir, "") }

// LoadMetaIn is [LoadMeta] for a caller that knows where this machine keeps
// the session's workspace: a folder whose meta.json names none (a sealed tree
// just materialized here) resolves its sealed paths against workspace, and
// answers it as the Meta's workspace.
func LoadMetaIn(dir, workspace string) (Meta, error) {
	meta, err := readMeta(dir)
	if err != nil {
		return Meta{}, err
	}
	if strings.TrimSpace(meta.Workspace) == "" {
		meta.Workspace = workspace
	}
	meta, err = overlayTruth(dir, meta)
	// K3 keeps persisted paths portable; callers use native local drive paths.
	if runtime.GOOS == "windows" {
		for _, field := range []*string{&meta.Workspace, &meta.Origin, &meta.FromWorkspace} {
			if windowsSource(*field) {
				*field = filepath.FromSlash(*field)
			}
		}
	}
	return meta, err
}

// readMeta reads meta.json alone: the derived summary, plus whatever truth a
// legacy folder keeps beside it.
func readMeta(dir string) (Meta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, placeMeta))
	if errors.Is(err, fs.ErrNotExist) {
		return Meta{}, nil
	}
	if err != nil {
		return Meta{}, err
	}
	var meta Meta
	if json.Unmarshal(raw, &meta) != nil || strings.TrimSpace(meta.ID) == "" {
		return Meta{}, nil
	}
	// A TITLE THAT IS THE NAMER'S OWN INSTRUCTION IS NOT A TITLE ([healedTitle],
	// title.go), and this file is where that name landed: [Agent.stampTitle]
	// wrote it over the placeholder the person's own opening words were.
	//
	// So the bad name is dropped on the way IN — nothing on disk is rewritten,
	// because meta.json is a citation and not the record — and the placeholder
	// is read back out of the journal to stand in its place, exactly as it did
	// before the name arrived. Only a folder that actually holds one of these
	// pays for that read ([openingPlaceholder]), and the next thing said in the
	// session stamps the words back onto the file ([Agent.stampUserLocked]).
	if !meta.LiteralName {
		title := healedTitle(meta.Title)
		if strings.TrimSpace(meta.Title) != "" && title == "" {
			title = healedTitle(openingPlaceholder(dir))
		}
		meta.Title = title
	}
	meta.ShortTitle = "" // Old tab labels no longer participate in naming.
	return meta, nil
}

// SetArchived marks or unmarks one conversation as put away, through the same
// meta file every other fact about the session rides. A folder with no
// conversation in it is refused rather than given a meta that claims one.
func SetArchived(dir string, archived bool) error {
	return withMetaLock(dir, func() error {
		meta, err := LoadMeta(dir)
		if err != nil {
			return err
		}
		if strings.TrimSpace(meta.ID) == "" {
			return fmt.Errorf("no conversation at %s", dir)
		}
		if meta.Archived == archived {
			return nil
		}
		meta.Archived = archived
		return saveMetaLocked(dir, meta)
	})
}

// SetTaskArchived changes one task's visibility under the conversation's metadata
// lock. It never changes the task index, execution state, or conversation archive.
func SetTaskArchived(dir, sessionID, taskID string, archived bool) error {
	sessionID, taskID = strings.TrimSpace(sessionID), strings.TrimSpace(taskID)
	if sessionID == "" || taskID == "" {
		return fmt.Errorf("put away task: missing conversation or task id")
	}
	return withMetaLock(dir, func() error {
		meta, err := LoadMeta(dir)
		if err != nil {
			return err
		}
		if meta.ID != sessionID {
			return fmt.Errorf("put away task: conversation does not match %s", dir)
		}
		if archived {
			if meta.ArchivedTasks == nil {
				meta.ArchivedTasks = make(map[string]bool)
			}
			meta.ArchivedTasks[taskID] = true
		} else {
			delete(meta.ArchivedTasks, taskID)
		}
		return saveMetaLocked(dir, meta)
	})
}

// SaveMeta writes the identity whole, temp-and-rename, never partially: a
// picker that reads a half-written meta.json would draw a phantom row. In the
// cell layout the truth-only fields go to .cell/ first and meta.json keeps the
// summary alone, so no field lives in two files.
func SaveMeta(dir string, meta Meta) error {
	return withMetaLock(dir, func() error { return saveMetaLocked(dir, meta) })
}

// saveMetaLocked preserves immutable identity while a metadata transaction holds the lock.
func saveMetaLocked(dir string, meta Meta) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("save session meta: no session directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save session meta: %w", err)
	}
	current, err := LoadMeta(dir)
	if err != nil {
		return fmt.Errorf("read session identity: %w", err)
	}
	if err := validateWorkspacePolicy(meta.WorkspacePolicy); err != nil {
		return err
	}
	// An older snapshot must never clear the Library exclusion.
	meta.MinimalContext = meta.MinimalContext || current.MinimalContext
	if current.WorkspacePolicy != nil {
		if meta.WorkspacePolicy != nil && *meta.WorkspacePolicy != *current.WorkspacePolicy {
			return fmt.Errorf("save session meta: workspace policy cannot be replaced")
		}
		meta.WorkspacePolicy = current.WorkspacePolicy
	}
	if current.ChatURI != "" {
		if meta.ChatURI != "" && meta.ChatURI != current.ChatURI {
			return fmt.Errorf("save session meta: conversation identity cannot be replaced")
		}
		meta.ChatURI = current.ChatURI
	}
	if meta.Scope == "" {
		meta.Scope = current.Scope
	}
	meta.AgentIdentity = keptAgentIdentity(current, meta)
	meta.AgentIdentity, err = protectAgentIdentity(meta.AgentIdentity)
	if err != nil {
		return fmt.Errorf("save agent identity: %w", err)
	}
	// K3: schema paths use slashes even when their source machine is Windows.
	for _, field := range []*string{&meta.Workspace, &meta.Origin, &meta.FromWorkspace} {
		if windowsSource(*field) {
			*field = strings.ReplaceAll(*field, "\\", "/")
		} else {
			*field = filepath.ToSlash(*field)
		}
	}
	meta.Build = buildinfo.String()
	if path := layoutOf(dir).metaTruth(dir); path != "" {
		if err := writeTruth(dir, path, meta); err != nil {
			return fmt.Errorf("save session meta: %w", err)
		}
		meta = meta.derived()
	}
	if err := writeJSONAtomic(filepath.Join(dir, placeMeta), meta); err != nil {
		return fmt.Errorf("save session meta: %w", err)
	}
	return nil
}

// writeJSONAtomic preserves file identity for identical JSON. It checks size
// before comparing bytes; changed values still land whole through a private
// temporary file and atomic rename.
func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	switch value := v.(type) {
	case Meta:
		if value.AgentIdentity != nil {
			raw = value.AgentIdentity.PreserveJSON(raw)
		}
	case SessionTruth:
		if value.AgentIdentity != nil {
			raw = value.AgentIdentity.PreserveJSON(raw)
		}
	}
	raw = append(raw, '\n')
	if sameFileBytes(path, raw) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".meta-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := fsreplace.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// sameFileBytes rejects nonregular files before reading; only equal sizes need
// a content comparison. Read failures leave replacement to the atomic writer.
func sameFileBytes(path string, raw []byte) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(raw)) {
		return false
	}
	previous, err := os.ReadFile(path)
	return err == nil && bytes.Equal(previous, raw)
}

// MovedCopyWord is how every surface marks a chat that works in its own copy
// of a project that lives on another machine: "proj-a (copy from another
// machine)". It is one const because the footer (internal/tui3's [movedWord])
// and the home screen's project rows must say the same thing about the same
// chat, and two spellings would drift apart the day one of them was reworded.
//
// It names the machine the project is ON and not a folder here: the folder
// the chat works in is its own work/, which says nothing anybody can act on,
// and the origin folder is not on this machine — a label that repeated its
// name without the marker would be claiming a local folder that is not there.
const MovedCopyWord = " (copy from another machine)"

package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/acl"
)

// ── A WORKSTREAM'S FILES, KEPT ─────────────────────────────────────────────
//
// Files ([factory.WorkstreamFile]) live in the workstreams database beside
// the workstreams themselves, one row per file, so a change to one file is a
// write of that one row and never moves a workstream's rev:
//
//   - workstream_files: one row per file, the file as JSON.
//   - workstream_file_seeds: one row per workstream whose files were folded
//     in from its pages, sources and canvases and given a Decisions document.
//     The fold runs once per workstream; what it made is the workstream's
//     own from then on, to rename, move or delete.
//
// AN UPLOAD'S BYTES are kept on disk, content-addressed by their sha256, under
// WorkstreamBlobsDir. Two uploads of the same bytes share one copy, and a copy
// is let go only when no file names it.
//
// The tables are made on first use rather than in workstreamsSchema, so a
// server that never kept a file never carries them.

// WorkstreamBlobsDir is the folder upload bytes are kept in. Its name begins
// with the workstreams' prefix ([IsWorkstreamsFile]), so a look at the floor
// never reads it as a job.
const WorkstreamBlobsDir = "factory-workstreams.blobs"

// ErrFileStale is a file write whose rev is not the one kept.
var ErrFileStale = errors.New("this file changed since you read it; read it again, then make the change")

// ErrFileGone is a file that is not kept.
var ErrFileGone = errors.New("file not found")

const workstreamFilesSchema = `
CREATE TABLE IF NOT EXISTS workstream_files (
	ws  TEXT NOT NULL,
	id  TEXT NOT NULL,
	rev INTEGER NOT NULL,
	doc TEXT NOT NULL,
	PRIMARY KEY (ws, id)
);
CREATE TABLE IF NOT EXISTS workstream_file_output_links (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL,
	file TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS workstream_file_seeds (
	ws TEXT PRIMARY KEY,
	at TEXT NOT NULL
);
`

// filesDB is the workstreams database with the file tables made. create is
// false for a read, which answers nil when the server never kept anything.
func (st *Store) filesDB(create bool) (*sql.DB, error) {
	db, err := st.wsDB(create)
	if err != nil || db == nil {
		return db, err
	}
	if _, err := db.Exec(workstreamFilesSchema); err != nil {
		return nil, err
	}
	return db, nil
}

func readFiles(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, ws string) (map[string]factory.WorkstreamFile, error) {
	rows, err := q.Query(`SELECT id, rev, doc FROM workstream_files WHERE ws = ?`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]factory.WorkstreamFile{}
	for rows.Next() {
		var id, doc string
		var rev int
		if err := rows.Scan(&id, &rev, &doc); err != nil {
			return nil, err
		}
		var f factory.WorkstreamFile
		if err := json.Unmarshal([]byte(doc), &f); err != nil {
			return nil, errors.New("the workstream's files cannot be read")
		}
		f.ID, f.WS, f.Rev = id, ws, rev
		if f.UsedBy == nil {
			f.UsedBy = []string{}
		}
		out[id] = f
	}
	return out, rows.Err()
}

// WorkstreamFiles are every file ws keeps, deleted ones included, by id. A
// workstream with none answers an empty map.
func (st *Store) WorkstreamFiles(ws string) (map[string]factory.WorkstreamFile, error) {
	db, err := st.filesDB(false)
	if err != nil || db == nil {
		return map[string]factory.WorkstreamFile{}, err
	}
	return readFiles(db, ws)
}

// FilesSeeded is whether ws's files were already folded in.
func (st *Store) FilesSeeded(ws string) (bool, error) {
	db, err := st.filesDB(false)
	if err != nil || db == nil {
		return false, err
	}
	var n int
	err = db.QueryRow(`SELECT count(*) FROM workstream_file_seeds WHERE ws = ?`, ws).Scan(&n)
	return n > 0, err
}

// FileEdit is what one EditWorkstreamFiles call does to one workstream's
// files: edit sees them all, may add, change or delete entries, and names
// the ids it changed. Seed, when true, marks the workstream as folded in in
// the same transaction.
type FileEdit func(files map[string]factory.WorkstreamFile) (changed []string, seed bool, err error)

// EditWorkstreamFiles changes any number of ws's files in one save, under the
// workstreams' cross-process lock, and answers every file as saved. Each
// changed file still present has its rev counted up by one; one edit removed
// is deleted for good. An error from edit writes nothing.
func (st *Store) EditWorkstreamFiles(ws string, now string, edit FileEdit) (map[string]factory.WorkstreamFile, error) {
	return st.EditWorkstreamFilesWithReceipt(ws, now, nil, edit)
}

func (st *Store) EditWorkstreamFilesWithReceipt(ws, now string, receipt *FileCreationReceipt, edit FileEdit) (map[string]factory.WorkstreamFile, error) {
	if _, err := st.filesDB(true); err != nil {
		return nil, err
	}
	var out map[string]factory.WorkstreamFile
	err := st.wsTx(func(tx *sql.Tx) error {
		files, err := readFiles(tx, ws)
		if err != nil {
			return err
		}
		before := make(map[string]int, len(files))
		for id, f := range files {
			before[id] = f.Rev
		}
		changed, seed, err := edit(files)
		if err != nil {
			return err
		}
		for _, id := range changed {
			f, ok := files[id]
			if !ok {
				if _, err := tx.Exec(`DELETE FROM workstream_files WHERE ws = ? AND id = ?`, ws, id); err != nil {
					return err
				}
				if _, err := tx.Exec(`DELETE FROM workstream_file_output_links WHERE id = ? OR (source = ? AND file = ?)`, id, ws, id); err != nil {
					return err
				}
				continue
			}
			f.ID, f.WS, f.Rev = id, ws, before[id]+1
			if f.UsedBy == nil {
				f.UsedBy = []string{}
			}
			files[id] = f
			doc, err := json.Marshal(f)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO workstream_files (ws, id, rev, doc) VALUES (?, ?, ?, ?)
				ON CONFLICT (ws, id) DO UPDATE SET rev = excluded.rev, doc = excluded.doc`, ws, id, f.Rev, string(doc)); err != nil {
				return err
			}
			if receipt != nil && before[id] == 0 {
				if err := receipt.record(tx, f); err != nil {
					return err
				}
			}
		}
		if seed {
			if _, err := tx.Exec(`INSERT INTO workstream_file_seeds (ws, at) VALUES (?, ?) ON CONFLICT DO NOTHING`, ws, now); err != nil {
				return err
			}
		}
		out = files
		return nil
	})
	return out, err
}

// DropWorkstreamFiles lets go of every file ws keeps and its seed mark, when
// the workstream itself is deleted. Blobs no file names any more are let go
// by the next [Store.DropUnusedBlob].
func (st *Store) DropWorkstreamFiles(ws string) error {
	db, err := st.filesDB(false)
	if err != nil || db == nil {
		return err
	}
	return st.wsTx(func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM workstream_file_output_links WHERE id IN (SELECT id FROM workstream_files WHERE ws = ?)`,
			`DELETE FROM workstream_file_output_links WHERE source = ?`,
			`DELETE FROM workstream_files WHERE ws = ?`,
			`DELETE FROM workstream_file_seeds WHERE ws = ?`,
		} {
			if _, err := tx.Exec(q, ws); err != nil {
				return err
			}
		}
		return nil
	})
}

// WorkstreamParent is the workstream ws sits inside, empty for one at the
// top. It is read straight from the kept document, so a workstream saved by a
// build that knows about nesting is answered rightly by one that does not
// decode the field.
func (st *Store) WorkstreamParent(ws string) (string, error) {
	db, err := st.wsDB(false)
	if err != nil || db == nil {
		return "", err
	}
	var parent sql.NullString
	err = db.QueryRow(`SELECT json_extract(doc, '$.parent') FROM workstreams WHERE id = ?`, ws).Scan(&parent)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return parent.String, nil
}

// ── blobs ──

var blobName = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (st *Store) blobPath(sha string) (string, error) {
	if !blobName.MatchString(sha) {
		return "", ErrFileGone
	}
	return filepath.Join(st.root, WorkstreamBlobsDir, sha[:2], sha), nil
}

// PutBlob keeps data and answers the sha256 it is kept under. The same bytes
// kept twice are one copy.
func (st *Store) PutBlob(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	path, err := st.blobPath(sha)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); err == nil {
		return sha, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".blob-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return sha, os.Rename(tmp.Name(), path)
}

// BlobPath is where the bytes kept under sha are on disk, for a reader that
// takes a path (a PDF's text layer).
func (st *Store) BlobPath(sha string) (string, error) {
	path, err := st.blobPath(sha)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", ErrFileGone
	}
	return path, nil
}

// Blob is the bytes kept under sha.
func (st *Store) Blob(sha string) ([]byte, error) {
	path, err := st.blobPath(sha)
	if err != nil {
		return nil, err
	}
	note("upload blob")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrFileGone
	}
	return data, err
}

// DropUnusedBlob lets go of the bytes kept under sha when no file of any
// workstream names them any more.
func (st *Store) DropUnusedBlob(sha string) error {
	path, err := st.blobPath(sha)
	if err != nil {
		return nil
	}
	db, err := st.filesDB(false)
	if err != nil || db == nil {
		return err
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM workstream_files WHERE json_extract(doc, '$.upload.blob') = ?`, sha).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// SortFiles orders files folders first, then by name, the id breaking a tie
// so the order never wobbles between two reads.
func SortFiles(files []factory.WorkstreamFile) {
	sort.Slice(files, func(i, j int) bool {
		fi, fj := files[i].Kind == factory.FileFolder, files[j].Kind == factory.FileFolder
		if fi != fj {
			return fi
		}
		if files[i].Name != files[j].Name {
			return files[i].Name < files[j].Name
		}
		return files[i].ID < files[j].ID
	})
}

// ErrFileFolderMove refuses a folder sent to another workstream: what is
// inside it would have to follow, and a move between workstreams is of files.
var ErrFileFolderMove = errors.New("a folder moves only within its own workstream")

// ErrFileNoFolder refuses a move into a folder the other workstream does not
// keep live.
var ErrFileNoFolder = errors.New("that folder is not one of that workstream's folders")

// ErrFileIDTaken refuses a move that would land on a file id the other
// workstream already keeps.
var ErrFileIDTaken = errors.New("that workstream already keeps a file with this id")

// MoveWorkstreamFiles sends ids from one workstream's Files to another's, all
// or none, in one save (Bring along: what a chat made lands in the new
// workstream's Files once). EACH FILE STAYS ITSELF: its id, its maker, the
// task it came from and an upload's bytes (kept by their sha256, which no
// workstream owns). A document takes its page and the page's versions with
// it, so its words and its history follow. Folder is where they land in to
// ("" is the top); a folder, a deleted file and a file from elsewhere are
// refused. It answers the moved files as to now keeps them; the caller moves
// a document's live text (the docs store keys it by workstream).
func (st *Store) MoveWorkstreamFiles(from, to string, ids []string, folder, now, by string) ([]factory.WorkstreamFile, error) {
	return st.moveWorkstreamFiles(from, to, ids, folder, now, by, nil)
}

// ErrCanvasNeedsOrganize requires the checked move path for canvas files.
var ErrCanvasNeedsOrganize = errors.New("moving a canvas across workstreams requires revisioned organize")

// ErrImportedFileNeedsOrganize keeps imported files with their source records.
var ErrImportedFileNeedsOrganize = errors.New("moving an imported file across workstreams requires revisioned organize")

// FileMoveAccess reads access facts from the transaction that moves the files.
type FileMoveAccess struct {
	Policy acl.Policy
	Teams  []Team
	Grants func(kind, id string) ([]acl.Grant, error)
}

type FileMoveGuard struct {
	SourceRev, DestinationRev int
	Revisions                 map[string]int
	Preview                   bool
	CheckMove                 func(FileMoveAccess, factory.OrgWorkstream, factory.OrgWorkstream, map[string]factory.WorkstreamFile) error
	CheckCanvas               func(factory.OrgCanvas) error
}

func (st *Store) OrganizeWorkstreamFiles(from, to string, ids []string, folder, now, by string, guard FileMoveGuard) ([]factory.WorkstreamFile, error) {
	var moved []factory.WorkstreamFile
	// Team membership lives beside SQLite. Keep its writer out while the
	// move checks membership and commits with the policy and grants.
	err := st.underLock(filepath.Join(st.root, "factory-teams.lock"), func() error {
		var err error
		moved, err = st.moveWorkstreamFiles(from, to, ids, folder, now, by, &guard)
		return err
	})
	return moved, err
}

func (st *Store) moveWorkstreamFiles(from, to string, ids []string, folder, now, by string, guard *FileMoveGuard) ([]factory.WorkstreamFile, error) {
	if _, err := st.filesDB(true); err != nil {
		return nil, err
	}
	var out []factory.WorkstreamFile
	err := st.wsTx(func(tx *sql.Tx) error {
		src, err := readFiles(tx, from)
		if err != nil {
			return err
		}
		dst, err := readFiles(tx, to)
		if err != nil {
			return err
		}
		if folder != "" {
			if f, ok := dst[folder]; !ok || f.DeletedAt != nil || f.Kind != factory.FileFolder {
				return ErrFileNoFolder
			}
		}
		var workstreams factory.OrgWorkstreams
		if guard != nil {
			workstreams, err = readWorkstreams(tx)
			if err != nil {
				return err
			}
			if workstreams[from].Rev != guard.SourceRev || workstreams[to].Rev != guard.DestinationRev {
				return ErrFileStale
			}
		}
		var pages []string
		var canvases factory.OrgCanvases
		var backingChanged, canvasesChanged bool
		fromWS, toWS := workstreams[from], workstreams[to]
		if guard != nil {
			if guard.CheckMove == nil {
				return errors.New("a revisioned file move requires a permission check")
			}
			policy, err := readPolicy(tx)
			if err != nil {
				return err
			}
			teams, err := st.Teams()
			if err != nil {
				return err
			}
			access := FileMoveAccess{Policy: policy, Teams: teams, Grants: func(kind, id string) ([]acl.Grant, error) {
				rows, err := tx.Query(`SELECT `+grantColumns+` FROM grants WHERE resource_kind = ? AND resource_id = ? ORDER BY id`, kind, id)
				if err != nil {
					return nil, err
				}
				return scanGrants(rows)
			}}
			if err := guard.CheckMove(access, fromWS, toWS, src); err != nil {
				return err
			}
		}
		for _, id := range ids {
			f, ok := src[id]
			if !ok || f.DeletedAt != nil {
				return ErrFileGone
			}
			if f.Kind == factory.FileFolder {
				return ErrFileFolderMove
			}
			if _, taken := dst[id]; taken {
				return ErrFileIDTaken
			}
			if guard == nil {
				if f.CanvasID != "" {
					return ErrCanvasNeedsOrganize
				}
				if f.Source != "" {
					return ErrImportedFileNeedsOrganize
				}
			}
			if guard != nil {
				if guard.Revisions[id] != f.Rev {
					return ErrFileStale
				}
				chatOutput := f.FromChat != "" || f.MadeBy.Kind == factory.MakerChat
				if f.Source != "" {
					at := slices.IndexFunc(fromWS.Sources, func(source factory.WorkstreamSource) bool { return source.ID == f.Source })
					if at < 0 {
						return ErrFileGone
					}
					source := fromWS.Sources[at]
					chatOutput = chatOutput || source.Kind == "chat"
					if !chatOutput {
						if slices.ContainsFunc(toWS.Sources, func(s factory.WorkstreamSource) bool { return s.ID == source.ID }) {
							return ErrFileIDTaken
						}
						if !guard.Preview {
							fromWS.Sources = slices.Delete(slices.Clone(fromWS.Sources), at, at+1)
							toWS.Sources = append(slices.Clone(toWS.Sources), source)
							backingChanged = true
						}
					}
				}
				if !chatOutput && f.CanvasID != "" {
					if canvases == nil {
						canvases, err = st.readCanvases(tx)
						if err != nil {
							return err
						}
					}
					canvas, ok := canvases[f.CanvasID]
					if !ok || canvas.Workstream != from {
						return ErrFileGone
					}
					if guard.CheckCanvas == nil {
						return ErrFileGone
					}
					if err := guard.CheckCanvas(canvas); err != nil {
						return err
					}
					if !guard.Preview {
						canvas.Workstream, canvas.UpdatedBy = to, by
						if !canvas.AgentCreated && !(canvas.PolicyPrivate && canvas.Private) {
							canvas.Owner = toWS.Owner
						}
						if toWS.Private || toWS.Space || canvas.PolicyPrivate && canvas.Private {
							canvas.Shares = nil
							if _, err := dropGrantsOn(tx, "canvas", canvas.ID); err != nil {
								return err
							}
						}
						parent := "workstream"
						if toWS.Space {
							parent = "space"
						}
						if _, err := tx.Exec(`UPDATE resources SET parent_kind=?, parent_id=?, owner_kind=?, owner_id=? WHERE kind='canvas' AND id=?`,
							parent, to, canvas.Owner.Kind, canvas.Owner.ID, canvas.ID); err != nil {
							return err
						}
						canvases[canvas.ID] = canvas
						canvasesChanged, backingChanged = true, true
					}
				}
				if !chatOutput && f.Kind == factory.FileDocument {
					samePage := func(p factory.WorkstreamPage) bool { return p.ID == f.PageID }
					if f.PageID == "" || !slices.ContainsFunc(workstreams[from].Pages, samePage) {
						return ErrFileGone
					}
					if slices.ContainsFunc(workstreams[to].Pages, samePage) {
						return ErrFileIDTaken
					}
				}
				if guard.Preview {
					f.OutputLink = chatOutput || f.OutputLink
					out = append(out, f)
					continue
				}
				if chatOutput {
					short, err := linkChatOutput(tx, dst, f, to, folder, now, by)
					if err != nil {
						return err
					}
					out = append(out, short)
					continue
				}
			}
			f.WS, f.Folder, f.Rev, f.ChangedBy = to, folder, f.Rev+1, by
			if at, err := time.Parse(time.RFC3339Nano, now); err == nil {
				f.ChangedAt = at
			}
			doc, err := json.Marshal(f)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM workstream_files WHERE ws = ? AND id = ?`, from, id); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO workstream_files (ws, id, rev, doc) VALUES (?, ?, ?, ?)`, to, id, f.Rev, string(doc)); err != nil {
				return err
			}
			dst[id] = f
			out = append(out, f)
			if f.Kind == factory.FileDocument && f.PageID != "" {
				pages = append(pages, f.PageID)
			}
		}
		if len(pages) == 0 && !backingChanged {
			return nil
		}
		if workstreams == nil {
			workstreams, err = readWorkstreams(tx)
			if err != nil {
				return err
			}
		}
		a, okA := workstreams[from]
		b, okB := workstreams[to]
		if !okA || !okB {
			return ErrFileGone
		}
		for _, pid := range pages {
			at := slices.IndexFunc(a.Pages, func(p factory.WorkstreamPage) bool { return p.ID == pid })
			if at < 0 {
				continue
			}
			p := a.Pages[at]
			p.Parent = ""
			a.Pages = slices.Delete(slices.Clone(a.Pages), at, at+1)
			b.Pages = append(slices.Clone(b.Pages), p)
			if _, err := tx.Exec(`UPDATE page_versions SET ws = ? WHERE ws = ? AND page = ?`, to, from, pid); err != nil {
				return err
			}
		}
		if guard != nil {
			a.Sources, b.Sources = fromWS.Sources, toWS.Sources
			a.Rev++
			b.Rev++
		}
		if canvasesChanged {
			if err := putCanvases(tx, canvases); err != nil {
				return err
			}
		}
		if err := putWorkstream(tx, normalizeWorkstream(a)); err != nil {
			return err
		}
		return putWorkstream(tx, normalizeWorkstream(b))
	})
	return out, err
}

// linkChatOutput keeps its target in the store so a project file cannot
// disclose the source chat, source file, or title to project readers.
func linkChatOutput(tx *sql.Tx, dst map[string]factory.WorkstreamFile, f factory.WorkstreamFile, to, folder, now, by string) (factory.WorkstreamFile, error) {
	sum := sha256.Sum256([]byte(f.WS + "\x00" + f.ID + "\x00" + to))
	id := "out_" + hex.EncodeToString(sum[:16])
	if existing, ok := dst[id]; ok {
		if existing.OutputLink && existing.DeletedAt == nil && existing.Folder == folder {
			return existing, nil
		}
		return factory.WorkstreamFile{}, ErrFileIDTaken
	}
	at, _ := time.Parse(time.RFC3339Nano, now)
	short := factory.WorkstreamFile{ID: id, WS: to, Rev: 1, Folder: folder, Kind: factory.FileShortcut,
		OutputLink: true, Name: "Chat output", MadeBy: factory.FileMaker{Kind: factory.MakerPerson, ID: by},
		CreatedAt: at, ChangedAt: at, ChangedBy: by, UsedBy: []string{}}
	doc, err := json.Marshal(short)
	if err != nil {
		return short, err
	}
	if _, err := tx.Exec("INSERT INTO workstream_files (ws,id,rev,doc) VALUES (?,?,?,?)", to, id, short.Rev, doc); err != nil {
		return short, err
	}
	if _, err := tx.Exec("INSERT INTO workstream_file_output_links (id,source,file) VALUES (?,?,?)", id, f.WS, f.ID); err != nil {
		return short, err
	}
	return short, nil
}

func (st *Store) WorkstreamOutputTarget(id string) (factory.FileTarget, error) {
	var out factory.FileTarget
	db, err := st.filesDB(false)
	if err != nil {
		return out, err
	}
	if db == nil {
		return out, ErrFileGone
	}
	err = db.QueryRow("SELECT source,file FROM workstream_file_output_links WHERE id = ?", id).Scan(&out.WS, &out.File)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrFileGone
	}
	return out, err
}

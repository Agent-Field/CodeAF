package api

import "github.com/Agent-Field/codeaf/internal/factory"

// ── A WORKSTREAM'S FILES ON THE WIRE ───────────────────────────────────────
//
// Files is a workstream's shared drive ([factory.WorkstreamFile]). Each file
// carries its own rev, so two people changing two files never refuse each
// other.
//
//	GET    /v1/workstreams/{id}/files[?q=words][&deleted=1]  -> WorkstreamFiles
//	POST   /v1/workstreams/{id}/files                     FileNew -> WorkstreamFile (201)
//	PATCH  /v1/workstreams/{id}/files/{fid}  If-Match:file rev  FilePatch -> WorkstreamFile, 412 stale
//	POST   /v1/workstreams/{id}/files/move                FilesMove -> WorkstreamFiles (the moved files; with to, into another workstream)
//	DELETE /v1/workstreams/{id}/files/{fid}               -> WorkstreamFile, now in Recently deleted
//	POST   /v1/workstreams/{id}/files/{fid}/restore       -> WorkstreamFile, back where it was
//	GET    /v1/workstreams/{id}/files/{fid}/content       -> an upload's bytes, typed as uploaded
//
// The first read of a workstream's files folds in what it kept before Files
// existed, once: every page becomes a document, every source a link, upload
// or repo, every canvas made inside it a canvas file, and a workstream with no
// decisions page gets a Decisions document. Nothing is copied: each file
// points at the page, canvas or address it always was.
//
// A child workstream reads its parent's files in From, read-only.
//
// Every change publishes workstream.changed with part "files" and the file's
// id; a change to a file's contents flags the running tasks that use it.

// PartFiles is the part a workstream.changed event names for a file.
const PartFiles = "files"

// WorkstreamFile is one file on the wire.
type WorkstreamFile = factory.WorkstreamFile

// WorkstreamFiles is a workstream's files: the live ones, the deleted ones
// when asked for, and the parent's when it has one the caller can see.
type WorkstreamFiles struct {
	Files []WorkstreamFile `json:"files"`
	// Deleted is Recently deleted, newest first; only with ?deleted=1.
	Deleted []WorkstreamFile `json:"deleted,omitempty"`
	// From is the parent workstream's files, read-only here.
	From *FilesFrom `json:"from,omitempty"`
}

// FilesFrom is the parent's files as a child reads them.
type FilesFrom struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Files []WorkstreamFile `json:"files"`
}

// FileNew is a file to make. Kind decides which of the rest it needs:
//
//   - folder, document: Name. A document is a new page, BodyMD its first words.
//   - canvas: CanvasID, a canvas already made inside this workstream.
//   - link: URL. repo: Repo ("owner/name").
//   - upload: Data (the bytes, base64 on the wire), Mime and Name.
//   - shortcut: Target, a file in another workstream the caller can see.
//
// MadeBy is the agent that made it, when one did (kind afi or chat, with its
// name); a person's file leaves it out and is stamped as the caller's.
type FileNew struct {
	FromChat string              `json:"from_chat,omitempty"`
	Kind     string              `json:"kind"`
	Name     string              `json:"name,omitempty"`
	Folder   string              `json:"folder,omitempty"`
	FromTask string              `json:"from_task,omitempty"`
	MadeBy   *factory.FileMaker  `json:"made_by,omitempty"`
	BodyMD   string              `json:"body_md,omitempty"`
	CanvasID string              `json:"canvas_id,omitempty"`
	URL      string              `json:"url,omitempty"`
	Repo     string              `json:"repo,omitempty"`
	Data     []byte              `json:"data,omitempty"`
	Mime     string              `json:"mime,omitempty"`
	Target   *factory.FileTarget `json:"target,omitempty"`
	// AfiTurn is the desk's Afi turn that made the file, sent only with
	// made_by kind "afi" (factory.TaskCreate.AfiTurn).
	AfiTurn string `json:"afi_turn,omitempty"`
}

// FilePatch is any subset of a file's name, task links, and whether its
// contents were just changed ("person" or "agent"). A document's rename
// renames its page.
type FilePatch struct {
	Name     *string   `json:"name,omitempty"`
	FromTask *string   `json:"from_task,omitempty"`
	UsedBy   *[]string `json:"used_by,omitempty"`
	Edited   string    `json:"edited,omitempty"`
}

// OrganizeFiles reviews or applies moves to a different workstream.
type OrganizeFiles struct {
	FilesMove
	SourceRev      int            `json:"source_rev"`
	DestinationRev int            `json:"destination_rev"`
	Revisions      map[string]int `json:"revisions"`
	Confirmed      bool           `json:"confirmed"`
}

type OrganizeFilesPreview struct {
	Source         string                   `json:"source"`
	To             string                   `json:"to"`
	SourceRev      int                      `json:"source_rev"`
	DestinationRev int                      `json:"destination_rev"`
	Folder         string                   `json:"folder"`
	USD            float64                  `json:"usd"`
	Files          []factory.WorkstreamFile `json:"files"`
}

// OrganizedFileReceipt maps a reviewed source file to its destination row.
type OrganizedFileReceipt struct {
	SourceFile string `json:"source_file"`
	File       string `json:"file"`
	Rev        int    `json:"rev"`
	Action     string `json:"action"`
}

type OrganizeFilesResult struct {
	WorkstreamFiles
	Receipts []OrganizedFileReceipt `json:"receipts"`
}

// FilesMove moves files into Folder ("" is the top), all or none.
type FilesMove struct {
	Files  []string `json:"files"`
	Folder string   `json:"folder"`
	// To sends the files to another workstream's Files (Folder is then one of
	// its folders, "" its top), each still itself. The caller edits both
	// workstreams and looks after this one or made every file it sends.
	To string `json:"to,omitempty"`
}

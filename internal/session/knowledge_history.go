package session

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/Agent-Field/codeaf/internal/knowledge"
	"github.com/Agent-Field/codeaf/internal/teams"
)

type knowledgeHistory struct {
	root    string
	profile string
	cache   *knowledgeHistoryCache
}

type knowledgeHistoryCache struct {
	mu    sync.Mutex
	files map[string]knowledgeHistoryFile
}

type knowledgeHistoryFile struct {
	info   os.FileInfo
	record knowledgeHistoryRecord
}

type knowledgeHistoryRecord struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Cwd       string `json:"cwd"`
	Workspace string `json:"workspace"`
	// Workstream is the conversation's workstream mark (workstream_mark.go).
	Workstream     string `json:"workstream"`
	MinimalContext bool   `json:"minimal_context"`
}

// KnowledgeHistory reads every saved conversation under the named places root,
// across projects and including archives and their saved task reports.
func KnowledgeHistory(placesRoot string, profile ...string) knowledge.History {
	h := knowledgeHistory{root: placesRoot, cache: &knowledgeHistoryCache{}}
	if len(profile) > 0 {
		h.profile = profile[0]
	}
	return h
}
func (h knowledgeHistory) Inventory(ctx context.Context) ([]knowledge.Journal, error) {
	owned := map[string]bool{}
	if h.profile != "" {
		roster, _, err := teams.ReadSnapshot(ctx, h.profile)
		if err != nil {
			return nil, err
		}
		for _, team := range roster.Teams {
			for _, member := range append(append([]teams.Member{}, team.Members...), team.FormerMembers...) {
				if member.FactoryStage || (team.FactoryManaged && member.Key == team.Manager) {
					owned[filepath.Clean(member.File)] = true
					owned[filepath.Clean(member.Key)] = true
				}
			}
		}
	}
	var previous map[string]knowledgeHistoryFile
	current := make(map[string]knowledgeHistoryFile)
	if h.cache != nil {
		h.cache.mu.Lock()
		defer h.cache.mu.Unlock()
		previous = h.cache.files
		defer func() { h.cache.files = current }()
	}
	readRecord := func(path string, info os.FileInfo, header bool) (knowledgeHistoryRecord, error) {
		if cached, ok := previous[path]; ok && os.SameFile(cached.info, info) && cached.info.Size() == info.Size() && cached.info.ModTime() == info.ModTime() && cached.info.Mode() == info.Mode() {
			current[path] = cached
			return cached.record, nil
		}
		file, err := os.Open(path)
		if err != nil {
			return knowledgeHistoryRecord{}, err
		}
		defer file.Close()
		var raw []byte
		if header {
			raw, err = readKnowledgeLine(bufio.NewReader(file))
		} else {
			raw, err = io.ReadAll(file)
		}
		if err != nil && err != io.EOF {
			return knowledgeHistoryRecord{}, err
		}
		var record knowledgeHistoryRecord
		if json.Unmarshal(raw, &record) != nil {
			record = knowledgeHistoryRecord{}
		}
		current[path] = knowledgeHistoryFile{info: info, record: record}
		return record, nil
	}
	buckets, err := os.ReadDir(h.root)
	if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	journals := []knowledge.Journal{}
	seen := map[string]bool{}
	owners := map[string]string{}
	jobOwners := map[string]string{}
	deletedOwners := map[string]bool{}
	add := func(path, session, project string, task bool) error {
		if seen[path] {
			return nil
		}
		owner, marked, err := knowledgeJobOwner(path)
		if err != nil {
			return err
		}
		job := owned[filepath.Clean(path)] || marked
		if inherited := jobOwners[filepath.Clean(path)]; inherited != "" {
			owner, job = inherited, true
		}
		owned[filepath.Clean(path)] = job
		jobOwners[filepath.Clean(path)] = owner
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		header, readErr := readRecord(path, info, true)
		if readErr != nil {
			seen[path] = true
			journals = append(journals, knowledge.Journal{ID: path, Session: session, Project: project, Size: info.Size(), Modified: info.ModTime(), Error: readErr.Error()})
			return nil
		}
		if header.Type == "session" {
			if header.ID != "" && !task {
				session = header.ID
			}
			if header.Cwd != "" {
				project = header.Cwd
			}
		}
		seen[path] = true
		journals = append(journals, knowledge.Journal{ID: path, Session: session, Project: project, Size: info.Size(), Modified: info.ModTime(), Job: job, JobOwner: owner})
		return nil
	}
	addTasks := func(dir, owner, file, project, run string) error {
		deleted, err := readTaskDeletions(file)
		if err != nil {
			journals = append(journals, knowledge.Journal{ID: dir, Error: err.Error()})
			return nil
		}
		blocked := map[string]bool{}
		if run != "" && len(deleted) > 0 {
			rows := readTaskIndexRows(TaskIndexPath(file), 0, false)
			receipts, err := taskCleanupReceipts(file)
			if err != nil {
				journals = append(journals, knowledge.Journal{ID: dir, Error: err.Error()})
				return nil
			}
			for id, receipt := range receipts {
				if deleted[id] {
					rows = append(rows, receipt.Rows...)
				}
			}
			for id, gone := range deleted {
				if gone {
					for child := range taskDeletionScope(rows, owner, id) {
						deleted[child] = true
					}
				}
			}
			for _, row := range rows {
				if row.SessionID == owner && deleted[row.ID] {
					blocked[TaskRecordPath(row.TranscriptURI)] = true
				}
			}
		}
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			journals = append(journals, knowledge.Journal{ID: dir, Error: err.Error()})
			return nil
		}
		for _, entry := range entries {
			if err = ctx.Err(); err != nil {
				return err
			}
			id := knowledgeTaskNumber(entry.Name())
			path := filepath.Join(dir, entry.Name())
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") || (run == "" && (id == "" || deleted[id])) || blocked[path] {
				continue
			}
			jobOwners[filepath.Clean(path)] = jobOwners[filepath.Clean(owners[owner])]
			identity := "task:" + owner + ":" + run + ":" + strings.TrimSuffix(entry.Name(), ".jsonl")
			if owned[filepath.Clean(owners[owner])] {
				owned[filepath.Clean(path)] = true
			}
			if _, err := os.Stat(owners[owner] + ".knowledge-job"); err == nil {
				owned[filepath.Clean(path)] = true
			}
			if err = add(path, identity, project, true); err != nil {
				return err
			}
		}
		return nil
	}
	for _, bucket := range buckets {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !bucket.IsDir() {
			continue
		}
		dir := filepath.Join(h.root, bucket.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			journals = append(journals, knowledge.Journal{ID: dir, Error: err.Error()})
			continue
		}
		for _, entry := range entries {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			id := strings.TrimSuffix(entry.Name(), ".jsonl")
			if flatMinimalContext(path) {
				deletedOwners[id] = true
				continue
			}
			owners[id] = path
			if err = add(path, id, "", false); err != nil {
				return nil, err
			}
		}
		for _, sessionDir := range BucketSessionDirs(dir) {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			place := Place{Dir: sessionDir}
			owners[place.ID()] = place.Transcript()
			if _, err = os.Stat(filepath.Join(filepath.Dir(owners[place.ID()]), conversationDeletedFile)); err == nil {
				deletedOwners[place.ID()] = true
				continue
			} else if !os.IsNotExist(err) {
				return nil, err
			}
			var meta knowledgeHistoryRecord
			metaPath := filepath.Join(place.Dir, placeMeta)
			metaInfo, metaErr := os.Stat(metaPath)
			if metaErr == nil {
				meta, metaErr = readRecord(metaPath, metaInfo, false)
				if meta.ID == "" {
					meta.Workspace = ""
				}
			}
			if metaErr != nil && !os.IsNotExist(metaErr) {
				journals = append(journals, knowledge.Journal{ID: place.Transcript(), Session: place.ID(), Error: metaErr.Error()})
				continue
			}
			// The exclusion covers both the chat and its tasks in sibling roots.
			if meta.MinimalContext || strings.TrimSpace(meta.Workstream) != "" {
				deletedOwners[place.ID()] = true
				continue
			}
			if err = add(place.Transcript(), place.ID(), meta.Workspace, false); err != nil {
				return nil, err
			}
			if err = addTasks(place.NodeJournals(), place.ID(), place.Transcript(), meta.Workspace, ""); err != nil {
				return nil, err
			}
		}
	}
	// Sibling roots are read only for the configured places root. A caller
	// importing a copied collection must never also import the machine's history.
	if filepath.Clean(h.root) == filepath.Clean(PlacesRoot()) {
		for _, root := range []string{LooseTasksRoot(), RunsRoot()} {
			sessions, readErr := os.ReadDir(root)
			if os.IsNotExist(readErr) {
				continue
			}
			if readErr != nil {
				journals = append(journals, knowledge.Journal{ID: root, Error: readErr.Error()})
				continue
			}
			for _, owner := range sessions {
				if err = ctx.Err(); err != nil {
					return nil, err
				}
				if !owner.IsDir() || deletedOwners[owner.Name()] {
					continue
				}
				dir := filepath.Join(root, owner.Name())
				file := owners[owner.Name()]
				if file == "" {
					file = filepath.Join(dir, placeTranscript)
				}
				if root == LooseTasksRoot() {
					if err = addTasks(dir, owner.Name(), file, "", ""); err != nil {
						return nil, err
					}
					continue
				}
				runs, readErr := os.ReadDir(dir)
				if readErr != nil {
					journals = append(journals, knowledge.Journal{ID: dir, Error: readErr.Error()})
					continue
				}
				for _, run := range runs {
					if run.IsDir() {
						if err = addTasks(filepath.Join(dir, run.Name()), owner.Name(), file, "", run.Name()); err != nil {
							return nil, err
						}
					}
				}
			}
		}
	}
	sort.Slice(journals, func(i, j int) bool { return journals[i].ID < journals[j].ID })
	return journals, nil
}

func knowledgeTaskNumber(name string) string {
	if !strings.HasSuffix(name, ".jsonl") {
		return ""
	}
	stem := strings.TrimSuffix(name, ".jsonl")
	if _, tail, found := strings.Cut(stem, "_"); found {
		stem = tail
	}
	id, _, _ := strings.Cut(stem, "-")
	if number, err := strconv.ParseUint(id, 10, 64); err != nil || number == 0 {
		return ""
	}
	return id
}

func (h knowledgeHistory) Read(ctx context.Context, journal knowledge.Journal, cursor knowledge.JournalCursor) (knowledge.JournalBatch, error) {
	result := knowledge.JournalBatch{Cursor: cursor}
	file, err := os.Open(journal.ID)
	if err != nil {
		return result, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return result, err
	}
	if info.Size() < cursor.Offset {
		return result, errors.New("knowledge source journal was truncated")
	}
	// The cursor's skip count is normally the remaining compaction window.
	// A negative count permanently excludes the rest of this journal.
	if cursor.Skip < 0 {
		result.Cursor.Offset = info.Size()
		return result, nil
	}
	prefixHash := func(length int64) (string, error) {
		bytes := make([]byte, min(length, 4096))
		_, err := file.ReadAt(bytes, 0)
		if err != nil && err != io.EOF {
			return "", err
		}
		sum := sha256.Sum256(bytes)
		return hex.EncodeToString(sum[:]), nil
	}
	if cursor.Offset > 0 && cursor.PrefixHash != "" {
		digest, err := prefixHash(cursor.Offset)
		if err != nil {
			return result, err
		}
		if digest != cursor.PrefixHash {
			return result, errors.New("knowledge source journal changed before its saved cursor")
		}
	}
	if cursor.Offset == 0 {
		// Preserve nearby previous-scope anchors without reading the whole chat
		// before its first batch. Metadata remains the fallback for older anchors.
		probe := bufio.NewReader(io.LimitReader(file, 16*1024*1024))
		first, readErr := readKnowledgeLine(probe)
		var header sessionHeader
		if readErr == nil && json.Unmarshal(first, &header) == nil && header.Type == "session" && header.Cwd == "" {
			for lines := 1; lines < 256; lines++ {
				if err = ctx.Err(); err != nil {
					return result, err
				}
				line, readErr := readKnowledgeLine(probe)
				if readErr == io.EOF {
					break
				}
				if readErr != nil {
					return result, readErr
				}
				var entry sessionEntry
				if json.Unmarshal(line, &entry) == nil && entry.Type == "knowledge_scope" {
					if entry.KnowledgePreviousProject != "" {
						result.Cursor.Scope = entry.KnowledgePreviousProject
					} else if entry.KnowledgeProject != "" {
						result.Cursor.Scope = entry.KnowledgeProject
					}
					break
				}
			}
		}
	}
	if _, err = file.Seek(cursor.Offset, io.SeekStart); err != nil {
		return result, err
	}
	reader := bufio.NewReaderSize(file, 64*1024)
	sessionID := journal.Session
	task := strings.HasPrefix(sessionID, "task:")
	var googleCalls map[string]bool
	for lines := 0; (lines < 256 && len(result.Sources) < 64) || (len(googleCalls) != 0 && lines < 512); lines++ {
		if err = ctx.Err(); err != nil {
			return result, err
		}
		line, readErr := readKnowledgeLine(reader)
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return result, readErr
		}
		offset := result.Cursor.Offset
		result.Cursor.Offset += int64(len(line))
		var entry sessionEntry
		if err = json.Unmarshal(line, &entry); err != nil {
			return result, fmt.Errorf("knowledge journal offset %d: invalid record", offset)
		}
		if entry.Type == googleDataRecord || entry.Type == "message" && replayGoogleResult(entry, &googleCalls) {
			result.Sources = nil
			result.Cursor.Offset = max(result.Cursor.Offset, info.Size())
			result.Cursor.Skip = -1
			return result, nil
		}
		switch entry.Type {
		case "session":
			var header sessionHeader
			if err = json.Unmarshal(line, &header); err != nil {
				return result, err
			}
			if header.Version > sessionFileVersion {
				return result, errors.New("knowledge source journal uses a newer format")
			}
			if header.ID != "" && !task {
				sessionID = header.ID
			}
			if header.Cwd != "" {
				result.Cursor.Scope = header.Cwd
			}
		case "knowledge_scope":
			result.Cursor.Scope = entry.KnowledgeProject
		case "compaction":
			result.Cursor.Skip = entry.Window
		case "message":
			if result.Cursor.Skip > 0 {
				result.Cursor.Skip--
				continue
			}
			mark := entry.Presentation
			if mark == nil {
				mark = legacyPresentation(entry)
			}
			if entry.Note || strings.TrimSpace(entry.Content) == "" || (entry.Role != "user" && entry.Role != "assistant") {
				continue
			}
			if entryRows(textMessage(entry.Role, entry.Content)) == 0 {
				continue
			}
			if entry.Role == "assistant" {
				if len(entry.ToolCalls) > 0 || (mark != nil && mark.Audience != "human" && (!task || entry.Presentation == nil || mark.Interrupted || mark.RoutineCompletion || mark.Attention)) {
					continue
				}
			} else if (task && mark == nil) || (mark != nil && mark.Audience != "human" && mark.Audience != "person") {
				// Task prompts contain copied context and instructions from the parent,
				// so only explicitly person-authored input is admitted as a user fact.
				continue
			}
			source := knowledge.Source{ID: fmt.Sprintf("%s:journal:%d", sessionID, offset), Session: sessionID, Project: result.Cursor.Scope, Role: entry.Role, TS: entry.Timestamp, Text: entry.Content}
			result.Sources = append(result.Sources, source)
		}
	}
	// A build may have inventoried this journal before a blinders launch.
	// Live scans check the agent's own place before capture instead.
	if h.root != "" && !task && len(result.Sources) > 0 {
		dir, _ := FolderOf(journal.ID)
		if libraryCaptureExcludedAt(dir, journal.ID) {
			result.Sources = nil
		}
	}
	result.Cursor.PrefixHash, err = prefixHash(result.Cursor.Offset)
	return result, err
}
func readKnowledgeLine(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		if len(line)+len(part) > 16*1024*1024 {
			return nil, errors.New("knowledge journal record exceeds 16 MiB")
		}
		line = append(line, part...)
		if err == bufio.ErrBufferFull {
			continue
		}
		return line, err
	}
}

// Both markers are durable ownership facts. The old factory marker identifies
// sibling stages even after their team roster has been replaced.
func knowledgeJobOwner(path string) (owner string, job bool, err error) {
	data, err := os.ReadFile(path + ".knowledge-job")
	if err == nil {
		job = true
		owner = path
		if strings.HasPrefix(strings.TrimSpace(string(data)), "job:") {
			owner = strings.TrimSpace(string(data))
		}
	} else if !os.IsNotExist(err) {
		return "", false, err
	}
	data, err = os.ReadFile(filepath.Join(filepath.Dir(path), "factory-owner.json"))
	if err == nil {
		job = true
		var saved struct {
			Root string
			Job  int
		}
		if json.Unmarshal(data, &saved) == nil && saved.Root != "" && saved.Job > 0 {
			owner = fmt.Sprintf("%s:%d", filepath.Clean(saved.Root), saved.Job)
		}
	} else if !os.IsNotExist(err) {
		return "", false, err
	}
	return owner, job, nil
}

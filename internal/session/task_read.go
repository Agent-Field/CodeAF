package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

// ReadSessionTasks is every task one conversation's checkpoint holds — running,
// waiting and finished — as the notices a surface draws, read off the disk
// without opening the conversation. A desktop app listing a conversation it is
// not holding reads this; a conversation that never had a task, or whose
// checkpoint cannot be read, answers nothing.
//
// A JOB IS NOT A TASK HERE, for the reason it is not one on the roster: the
// store keeps a background process as a row (jobrow.go), and it is published
// as a process.
func ReadSessionTasks(sessionFile string) []TaskNotice {
	document, ok := loadTaskCheckpoint(taskCheckpointPath(sessionFile))
	if !ok {
		return nil
	}
	out := make([]TaskNotice, 0, len(document.Nodes)+len(document.Runs))
	for _, record := range document.Nodes {
		if record.Kind == TaskKindJob {
			continue
		}
		state := record.State
		if record.Interrupted && !state.settled() {
			state = TaskInterrupted
		}
		out = append(out, TaskNotice{
			ID: record.ID, Title: record.Title, Kind: record.Kind, Parent: record.Parent, State: state,
			Brief: record.Brief, Report: record.Report, Result: record.Report, Changed: append([]string(nil), record.Changed...),
			CostUSD: record.CostUSD, StartedAt: record.StartedAt, EndedAt: record.EndedAt, Model: record.Model,
			Irreversible: record.Irreversible,
		})
	}
	for _, run := range document.Runs {
		if notice := runRowNotice(run); notice.Kind != TaskKindJob {
			out = append(out, notice)
		}
	}
	return out
}

// CheckTaskCheckpoint refuses an unreadable graph at an archive boundary.
func CheckTaskCheckpoint(sessionFile string) error {
	path := taskCheckpointPath(sessionFile)
	if path == "" {
		return nil
	}
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, ok := loadTaskCheckpoint(path); !ok {
		return errors.New("the conversation task checkpoint could not be read")
	}
	return nil
}

// NeedsTaskRecovery reports work an opener must settle or present. It reads the
// checkpoint, never the transcript; a completed and already announced task is
// history and needs no live agent.
func NeedsTaskRecovery(sessionFile string) bool {
	document, ok := loadTaskCheckpoint(taskCheckpointPath(sessionFile))
	if !ok {
		return false
	}
	for _, node := range document.Nodes {
		if taskNeedsAttention(node.State) || !node.Noted || node.NotedState != "" && node.NotedState != node.State {
			return true
		}
	}
	for _, run := range document.Runs {
		if run.Park != nil || taskNeedsAttention(runRowNotice(run).State) {
			return true
		}
	}
	return false
}

// NeedsProcessRecovery finds unfinished jobs even when the last presence was
// removed. A running record whose run the checkpoint already settled is not
// unfinished: the ending is known locally, so nobody has to open the chat (and
// take its lease) to learn it. This only reads; the record itself is repaired
// by the next recovery that holds the chat (recoverTasks).
func NeedsProcessRecovery(sessionFile string) bool {
	ended := map[int]JobNotice{}
	if document, ok := loadTaskCheckpoint(taskCheckpointPath(sessionFile)); ok {
		ended = knownJobEndings(document)
	}
	ask := ProcessPageAsk{Limit: ProcessPageMax}
	for {
		page, err := ReadProcessPage(context.Background(), sessionFile, ask)
		if err != nil || page.Incomplete {
			return true
		}
		for _, row := range page.Rows {
			if row.State != JobRunning {
				continue
			}
			if n, ok := ended[row.ID]; !ok || !sameJobRun(row.JobNotice, n) {
				return true
			}
		}
		if page.Next == "" {
			return false
		}
		ask.Cursor = page.Next
	}
}

// taskNeedsAttention includes a finished task whose decision still belongs to
// the person or model. Announcing that landing does not answer its question.
func taskNeedsAttention(state TaskState) bool {
	return !state.settled() || state == TaskUnverified
}

// ReadTaskMediaPages loads the owning checkpoint and tombstones once for a
// media request. A nil reader means enrichment must be skipped.
func ReadTaskMediaPages(ctx context.Context, transcript string) func(uint64) AppTaskView {
	path := taskCheckpointPath(transcript)
	var deleted map[string]bool
	raw, err := readTaskMediaFile(ctx, filepath.Join(filepath.Dir(path), taskDeletedFile))
	if !os.IsNotExist(err) && (err != nil || json.Unmarshal(raw, &deleted) != nil) {
		return nil
	}
	raw, err = readTaskMediaFile(ctx, path)
	if os.IsNotExist(err) {
		// A new conversation can have live calls before its first checkpoint.
		return func(uint64) AppTaskView { return AppTaskView{} }
	}
	if err != nil {
		return nil
	}
	// Media only needs the journal basename. Resolving the checkpoint codec
	// would also read conversation metadata outside this budget.
	document, err := decodeTasks(raw)
	if err != nil {
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	document = filterDeletedDocument(document, deleted)
	return func(id uint64) AppTaskView {
		if ctx.Err() != nil {
			return AppTaskView{}
		}
		return taskMediaPageOf(ctx, DirOf(transcript), document, id)
	}
}

func taskMediaPageOf(ctx context.Context, folder string, document taskDocument, id uint64) AppTaskView {
	for _, node := range document.Nodes {
		if node.ID == id && node.Kind != TaskKindJob && node.Kind != TaskKindQuick {
			return taskMediaPage(ctx, folder, node)
		}
	}
	for _, row := range document.Runs {
		if row.ID == id && row.Kind == "" {
			return runTaskMediaPage(ctx, folder, row)
		}
	}
	return AppTaskView{}
}

func taskMediaPage(ctx context.Context, folder string, node taskRecord) AppTaskView {
	view := AppTaskView{Title: node.Title}
	if path := taskMediaJournal(ctx, folder, node); path != "" {
		if record, ok := readTaskMediaTranscript(ctx, path); ok {
			record.Entries = record.Entries[record.Floor:]
			view.Steps = appStepsOfRecord(record)
			view.Step = len(view.Steps)
			view.StepsKnown = !record.skipped && record.Unreadable == ""
		}
	}
	return view
}

func runTaskMediaPage(ctx context.Context, folder string, row runRecord) AppTaskView {
	view := AppTaskView{Title: row.Title}
	key := planTaskID(row.PlanTask)
	if key == "" || key == "." || key == ".." || filepath.Base(key) != key {
		return view
	}
	root := taskHistoryDir(Place{Dir: folder, Owned: true}, filepath.Base(folder))
	file, err := openTaskHistoryPath(root, filepath.Join(key, planTrajectoryFile), false)
	if os.IsNotExist(err) && key != strconv.FormatUint(row.ID, 10) {
		file, err = openTaskHistoryPath(root, filepath.Join(strconv.FormatUint(row.ID, 10), planTrajectoryFile), false)
	}
	if err != nil {
		return view
	}
	defer file.Close()
	reader := &io.LimitedReader{R: taskMediaContextReader{ctx, file}, N: taskMediaFileLimit + 1}
	steps, _, complete := readAppTrajectorySteps(reader, 0)
	if reader.N > 0 && ctx.Err() == nil {
		view.Steps, view.StepsKnown, view.Step = steps, complete, len(steps)
	}
	return view
}

func readTaskMediaFile(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > taskMediaFileLimit {
		return nil, errTaskMediaFileLimit
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(taskMediaContextReader{ctx, file}, taskMediaFileLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > taskMediaFileLimit {
		return nil, errTaskMediaFileLimit
	}
	return raw, ctx.Err()
}

var errTaskMediaFileLimit = errors.New("task media file exceeds the read limit or is not regular")

// Media enrichment is optional. Limit replay work even when the caller has
// time left, and stop reading at its request deadline.
const taskMediaFileLimit = 4 << 20

func readTaskMediaTranscript(ctx context.Context, path string) (Record, bool) {
	file, err := os.Open(path)
	if err != nil {
		return Record{}, false
	}
	defer file.Close()
	reader := &io.LimitedReader{R: taskMediaContextReader{ctx, file}, N: taskMediaFileLimit + 1}
	replay, err := readJournal(reader, path, false)
	if err != nil || reader.N == 0 || ctx.Err() != nil {
		return Record{}, false
	}
	return transcriptFrom(replay, nil), true
}

type taskMediaContextReader struct {
	ctx context.Context
	io.Reader
}

func (r taskMediaContextReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(buf)
}

// taskMediaJournal resolves only direct children of the conversation's
// journal directories. A spelling through a home alias names the same file.
func taskMediaJournal(ctx context.Context, folder string, node taskRecord) string {
	legacy := LooseTasksRoot()
	for _, root := range []struct{ dir, anchor string }{
		{(Place{Dir: folder, Owned: true}).NodeJournals(), folder},
		{filepath.Join(legacy, filepath.Base(folder)), legacy},
	} {
		if root.dir == "" || ctx.Err() != nil {
			continue
		}
		base, baseErr := filepath.EvalSymlinks(root.anchor)
		relative, relErr := filepath.Rel(root.anchor, root.dir)
		dir, dirErr := filepath.EvalSymlinks(root.dir)
		if baseErr != nil || relErr != nil || dirErr != nil || dir != filepath.Join(base, relative) {
			continue
		}
		path := ""
		if name := filepath.Base(node.Journal); filepath.Ext(name) == ".jsonl" {
			path = filepath.Join(dir, name)
		} else if node.Journal == "" {
			path = findTaskMediaJournal(ctx, dir, node.ID)
		}
		if path == "" {
			continue
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

// Older checkpoints can omit the journal name. A directory that cannot be
// scanned within the enrichment limit leaves the optional labels unset.
func findTaskMediaJournal(ctx context.Context, dir string, id uint64) string {
	const maxEntries = 4096
	if ctx.Err() != nil {
		return ""
	}
	f, err := os.Open(dir)
	if err != nil {
		return ""
	}
	defer f.Close()
	entries, err := f.ReadDir(maxEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > maxEntries || ctx.Err() != nil {
		return ""
	}
	return latestTaskJournal(dir, id, entries)
}

// LiveTaskMediaPage reads the current recorder without following a stored path.
// The caller reads durable history through ReadTaskMediaPages.
func (a *Agent) LiveTaskMediaPage(id uint64) (AppTaskView, bool) {
	node := a.taskNode(id)
	if node == nil {
		return AppTaskView{}, false
	}
	node.graph.mu.Lock()
	recorder := node.room.recorder()
	title := node.spec.title
	fresh := node.admitBy != nil && node.attempt == 0
	node.graph.mu.Unlock()
	if recorder == nil {
		return AppTaskView{}, false
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return AppTaskView{
		Title: title, Steps: recorder.liveSteps(0), StepsKnown: fresh && !recorder.callsIncomplete,
	}, true
}

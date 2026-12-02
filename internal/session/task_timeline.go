package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ── A NODE'S TIMELINE: EVERY LIFE IT MOVED INTO, KEPT ──────────────────────
//
// [EventTaskPhase] is news: a surface watching sees the worker start, the
// check look, each repair round and the way back, and a surface opened later
// sees none of it. The timeline is the same moves KEPT, one JSON line each in
// `<journals>/<id>.timeline.jsonl` beside the node's pulse, written at the
// same two places the phase moves ([TaskNode.armBeat] and
// [Agent.enterPhase]) so it can never tell a different story from the card.
// Unlike the pulse it outlives the node: a finished task's page still says
// how many rounds it took.

const taskTimelineSuffix = ".timeline.jsonl"

// taskTimelineMost bounds what one node keeps; the oldest moves stay.
const taskTimelineMost = 200

var errTaskTimelineFull = errors.New("task timeline is full")

// TaskTimelineEvent is one move: the life the node went into, at when, and
// for a repair round which one of how many and the check's finding.
type TaskTimelineEvent struct {
	Phase  string    `json:"phase"`
	At     time.Time `json:"at"`
	Round  int       `json:"round,omitempty"`
	Rounds int       `json:"rounds,omitempty"`
	Text   string    `json:"text,omitempty"`
}

// timelinePath is where node id's timeline lives, "" with no store.
func (s *taskStore) timelinePath(id uint64) string {
	if s == nil || strings.TrimSpace(s.path) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), placeNodeJournals, fmt.Sprintf("%d%s", id, taskTimelineSuffix))
}

// recordTimeline appends e to n's timeline, best effort: a timeline that
// cannot be written leaves the work exactly as it was.
func (n *TaskNode) recordTimeline(e TaskTimelineEvent) {
	if n == nil || n.graph == nil {
		return
	}
	n.graph.mu.Lock()
	path := n.graph.store.timelinePath(n.id)
	n.graph.mu.Unlock()
	appendTaskTimeline(path, e)
}

func appendTaskTimeline(path string, e TaskTimelineEvent) {
	if path == "" {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	_ = appendArtifactIndex(path, func() ([]byte, error) {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.Size() > taskTimelineMost*512 {
			return nil, errTaskTimelineFull
		}
		line, err := json.Marshal(e)
		if err != nil {
			return nil, err
		}
		return append(line, '\n'), nil
	}, false)
}

// ReadTaskTimeline reads a timeline back, oldest first; a missing file is
// none.
func ReadTaskTimeline(path string) []TaskTimelineEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []TaskTimelineEvent
	scan := bufio.NewScanner(f)
	for scan.Scan() && len(out) < taskTimelineMost {
		var e TaskTimelineEvent
		if json.Unmarshal(scan.Bytes(), &e) == nil && e.Phase != "" {
			out = append(out, e)
		}
	}
	return out
}

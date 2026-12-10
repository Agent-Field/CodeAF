package serve

import (
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/lease"
)

// Queue projections are keyed by the actual visible job set, after fresh
// authorization and repository switches. They contain no access decisions.
// Keep only a bounded number of selections for the current board.
const queueViewMost = 256

type queueView struct {
	positions          map[int]int
	performance        []api.PipelinePerformance
	hasRuns, truncated bool
	week               *api.WeekJobSpend
}

type queueViews struct {
	mu     sync.Mutex
	board  *factory.Board
	day    string
	views  map[string]*queueView
	order  []string
	builds atomic.Int64
}

func (h *Handler) queueView(s factory.Snapshot, now time.Time) *queueView {
	c := &h.queueViews
	c.mu.Lock()
	defer c.mu.Unlock()
	day := now.Format(time.DateOnly) + " " + now.Location().String()
	var key []byte
	for _, it := range s.Items {
		key = strconv.AppendInt(key, int64(it.ID), 10)
		key = append(key, ',')
	}
	cache := s.Board != nil
	if cache && (c.board != s.Board || c.day != day) {
		c.board, c.day = s.Board, day
		c.views, c.order = map[string]*queueView{}, nil
	}
	if cache {
		if v := c.views[string(key)]; v != nil {
			return v
		}
	}
	performance, hasRuns, truncated := recordedPipelineRuns(s.Items)
	v := &queueView{positions: lease.QueuePositions(s.Items), performance: performance, hasRuns: hasRuns, truncated: truncated, week: recordedWeekJobSpend(s.Items, now)}
	c.builds.Add(1)
	if cache {
		if len(c.order) == queueViewMost {
			delete(c.views, c.order[0])
			c.order = c.order[1:]
		}
		c.views[string(key)] = v
		c.order = append(c.order, string(key))
	}
	return v
}

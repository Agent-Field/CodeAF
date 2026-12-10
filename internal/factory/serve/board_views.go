package serve

import (
	"maps"
	"sync"
	"sync/atomic"

	"github.com/Agent-Field/codeaf/internal/factory"
)

type workstreamBoard struct {
	mu     sync.Mutex
	board  *factory.Board
	member map[int]string
	groups map[string][]factory.Item
	counts map[string]workstreamCount
	builds atomic.Int64
}

// indexedWorkstreams caches facts, never visibility. Membership can change in
// SQLite without a job write, so it is a separate input to this projection.
func (h *Handler) indexedWorkstreams(member map[int]string) (map[string][]factory.Item, map[string]workstreamCount, error) {
	b, err := h.config.Store.SharedBoard()
	if err != nil {
		return nil, nil, err
	}
	c := &h.workstreamBoard
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.board == b && maps.Equal(c.member, member) {
		return c.groups, c.counts, nil
	}
	groups := map[string][]factory.Item{}
	counts := map[string]workstreamCount{}
	for _, it := range b.Items {
		id := h.jobWorkstreamOf(it, member)
		if id == "" {
			continue
		}
		groups[id] = append(groups[id], it)
		counts[id] = countJob(counts[id], it)
	}
	c.board, c.member, c.groups, c.counts = b, maps.Clone(member), groups, counts
	c.builds.Add(1)
	return groups, counts, nil
}

func countJob(c workstreamCount, it factory.Item) workstreamCount {
	c.total++
	if factory.Merged(it) {
		c.merged++
	}
	if it.State == factory.StateNeedsYou {
		c.needsYou++
	}
	return c
}

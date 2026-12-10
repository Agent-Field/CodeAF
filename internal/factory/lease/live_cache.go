package lease

import (
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/Agent-Field/codeaf/internal/factory/store"
)

// liveFileCache keeps only immutable holds, never the mutable claims document
// used by a locked change. Claims writes publish a complete file by rename.
type liveFileCache struct {
	mu     sync.RWMutex
	file   os.FileInfo
	leases []Lease
	parses atomic.Int64
}

func sameLiveFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && store.FileStamp(a) == store.FileStamp(b) && a.Mode() == b.Mode()
}

func (d *Desk) readLiveFile() ([]Lease, error) {
	// Elsewhere the file stamp lacks change time, so fail closed by rereading
	// rather than missing an in-place edit that preserves size and mtime.
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		doc, err := d.read()
		return slices.Clone(doc.Leases), err
	}
	c := &d.liveFile
	info, err := os.Stat(d.Path())
	if err == nil {
		c.mu.RLock()
		leases, hit := c.leases, sameLiveFile(c.file, info)
		c.mu.RUnlock()
		if hit {
			return slices.Clone(leases), nil
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Recheck after the cache lock: a burst of readers decodes a version once.
	info, err = os.Stat(d.Path())
	if err == nil && sameLiveFile(c.file, info) {
		return slices.Clone(c.leases), nil
	}
	c.file, c.leases = nil, nil
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.parses.Add(1)
	doc, err := d.read()
	if err != nil {
		return nil, err
	}
	// The stat precedes the read: a replacement during the read invalidates
	// this entry on the next call, without associating old holds with new identity.
	c.file, c.leases = info, doc.Leases
	return slices.Clone(c.leases), nil
}

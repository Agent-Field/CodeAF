package serve

import (
	"bytes"
	"container/list"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/pdfx"
	"golang.org/x/sync/singleflight"
)

// SEARCH FINDS AN UPLOAD BY WHAT IT SAYS, NOT ONLY BY ITS NAME (live2 E3
// F5). A text upload (a CSV, a Markdown or plain text file) is searched as
// its words, and a PDF by its text layer; a picture or anything else without
// words is found by its name alone. The words are read once per kept bytes
// and remembered by their sha256, so a search does not parse every PDF again.

// uploadWordsMost is the most of one upload's words a search reads.
const uploadWordsMost = 2 << 20

const (
	uploadWordCacheBytes = 64 << 20
	// Charge for the SHA and eviction bookkeeping so empty results also count.
	uploadWordEntryBytes = 128
)

// uploadWordCache is each upload's words, lowered, by the sha256 of its bytes.
type uploadWordCache struct {
	mu      sync.Mutex
	words   map[string]string
	oldest  list.List
	bytes   int
	reading singleflight.Group

	// extractPDF counts extraction work in tests. A live cache uses pdfx.
	extractPDF func(string) (string, error)
}

// uploadSays is whether f is an upload whose words contain q (already lowered).
func (h *Handler) uploadSays(f factory.WorkstreamFile, q string) bool {
	if f.Kind != factory.FileUpload || f.Upload == nil || f.Upload.Blob == "" {
		return false
	}
	return strings.Contains(h.uploadText(f.Upload), q)
}

// uploadText is an upload's words, lowered, or "" when it has none.
func (h *Handler) uploadText(u *factory.UploadBlob) string {
	c := &h.uploadWords
	if words, ok := c.find(u.Blob); ok {
		return words
	}
	value, _, _ := c.reading.Do(u.Blob, func() (any, error) {
		// The first reader may have filled the cache between the miss and
		// entry into the group. Read only if the result is still absent.
		if words, ok := c.find(u.Blob); ok {
			return words, nil
		}
		words := strings.ToLower(h.readUploadWords(u))
		c.remember(u.Blob, words)
		return words, nil
	})
	return value.(string)
}

func (c *uploadWordCache) find(sha string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	words, ok := c.words[sha]
	return words, ok
}

func (c *uploadWordCache) remember(sha, words string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.words == nil {
		c.words = map[string]string{}
	}
	c.words[sha] = words
	c.oldest.PushBack(sha)
	c.bytes += len(words) + uploadWordEntryBytes
	// A large upload only displaces enough older results to make it fit.
	for c.bytes > uploadWordCacheBytes {
		entry := c.oldest.Front()
		oldSHA := c.oldest.Remove(entry).(string)
		c.bytes -= len(c.words[oldSHA]) + uploadWordEntryBytes
		delete(c.words, oldSHA)
	}
}

// readUploadWords reads an upload's words from its kept bytes: the bytes
// themselves when they are text, a PDF's text layer, and nothing otherwise
// (or when they cannot be read: a search is never refused over one file).
func (h *Handler) readUploadWords(u *factory.UploadBlob) string {
	data, err := h.config.Store.Blob(u.Blob)
	if err != nil {
		return ""
	}
	if bytes.HasPrefix(data, []byte("%PDF-")) || u.Mime == "application/pdf" {
		path, err := h.config.Store.BlobPath(u.Blob)
		if err != nil {
			return ""
		}
		extract := h.uploadWords.extractPDF
		if extract == nil {
			extract = pdfx.Extract
		}
		text, err := extract(path)
		if err != nil {
			return ""
		}
		return cutWords(text)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return ""
	}
	return cutWords(string(data))
}

// cutWords is s cut to uploadWordsMost bytes, on a character's start.
func cutWords(s string) string {
	if len(s) <= uploadWordsMost {
		return s
	}
	end := uploadWordsMost
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	// A short prefix of a very large upload must own just the kept bytes.
	return strings.Clone(s[:end])
}

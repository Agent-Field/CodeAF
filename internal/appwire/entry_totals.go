package appwire

// FeatureEntryTotals is announced in hello when agents.entries pages read from
// a conversation's own journal carry `messages`, the whole transcript's totals.
const FeatureEntryTotals = "agents.entries.totals"

// EntryTotals counts the messages of a whole kept transcript, whichever page
// carries it: User is every message the person sent (queued ones included)
// and Answer every final answer the agent gave. An interim update between
// tool calls, a tool row, a notice and a summary are not messages. A page read
// from another computer's saved head, a hosted chat or a live view carries no
// totals, because this engine does not hold that whole transcript.
type EntryTotals struct {
	User   int `json:"user"`
	Answer int `json:"answer"`
}

// EntryCounter is an engine whose local agents.entries pages carry totals.
type EntryCounter interface{ CountsEntries() bool }

func withEntryTotalsFeature(hello Hello, e Engine) Hello {
	if c, ok := e.(EntryCounter); ok && c.CountsEntries() {
		hello = withFeature(hello, FeatureEntryTotals)
	}
	return hello
}

package main

import "github.com/Agent-Field/codeaf/internal/appwire"

// CountsEntries says local agents.entries pages carry the whole transcript's
// message totals ([appwire.FeatureEntryTotals]).
func (b *appBackend) CountsEntries() bool { return true }

// appEntryTotalsOf counts the messages among a whole shaped transcript: the
// person's messages and the agent's final answers, the same rows a page draws
// under those kinds.
func appEntryTotalsOf(all []appwire.Entry) appwire.EntryTotals {
	var totals appwire.EntryTotals
	for _, entry := range all {
		switch entry.Kind {
		case appwire.EntryUser:
			totals.User++
		case appwire.EntryAnswer:
			totals.Answer++
		}
	}
	return totals
}

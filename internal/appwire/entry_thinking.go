package appwire

// FeatureEntryThinkingMS is announced in hello when an engine says
// [Entry.ThinkingMS] on its agents' answers and updates: how long the agent
// thought before the message, live (entry.added) and read back
// (agents.entries).
const FeatureEntryThinkingMS = "agents.entry_thinking_ms"

// EntryThinkingTimer is an engine that times its agents' thinking onto their
// entries; it is the only thing [FeatureEntryThinkingMS] is announced on.
type EntryThinkingTimer interface{ TimesEntryThinking() bool }

func withEntryThinkingFeature(hello Hello, e Engine) Hello {
	if t, ok := e.(EntryThinkingTimer); ok && t.TimesEntryThinking() {
		hello = withFeature(hello, FeatureEntryThinkingMS)
	}
	return hello
}

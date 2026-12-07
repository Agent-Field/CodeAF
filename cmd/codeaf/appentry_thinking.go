package main

// TimesEntryThinking says this engine's answers and updates carry how long the
// agent thought before them ([appwire.FeatureEntryThinkingMS]): live from the
// turn's own reasoning clock, read back from the journal line the session
// kept it on.
func (b *appBackend) TimesEntryThinking() bool { return true }

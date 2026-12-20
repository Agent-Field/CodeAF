package serve

import "strings"

// appFailureWords is a run's failure as the app says it.
//
// The session's sentences are written for the terminal chat, where /model,
// /compact and models.fallbacks are things a person can type. In the app they
// are not, and the walkthrough of 2026-12-19 (#56) read them on a failed task
// verbatim. Each terminal door is said as the app's own: retry the task with a
// different model (the Retry form's "Use a different model"). The test reads
// the session and provider sources, so a reworded sentence there that this
// list misses fails it rather than reaching a task.
func appFailureWords(said string) string {
	for _, door := range terminalDoors {
		said = strings.ReplaceAll(said, door[0], door[1])
	}
	return said
}

// terminalDoors are the terminal's advice and the app's words for it, longest first.
var terminalDoors = [][2]string{
	{"a different model may answer — /model, or set models.fallbacks so this can move on its own", "retry it with a different model"},
	{"try a different model with /model, or set models.fallbacks so this can move on its own", "retry it with a different model"},
	{"a different model may hold it (/model), or /compact to lighten the conversation", "retry it with a different model"},
	{"A different model may answer (/model)", "Retry it with a different model"},
	{" — /model to pick another one yourself", ". Retry it with a different model"},
	{". /model to pick another one yourself", ". Retry it with a different model"},
	{", so /compact to lighten the conversation", ". Retry it with a different model"},
	{"pick another model with /model", "retry it with a different model"},
}

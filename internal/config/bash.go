package config

// The foreground-command handoff is a session setting rather than a tool
// timeout: it decides when the conversation moves on while the same process
// keeps running. Zero deliberately leaves the older timeout-only posture.
const (
	KeyBashBackgroundAfter     = "bash.background_after_seconds"
	DefaultBashBackgroundAfter = 30
	BashBackgroundAfterHint    = "seconds a foreground command runs before it is kept running as a background job and the chat moves on. 0 waits for the command's own timeout. A change lands on the next session."
)

// BashBackgroundAfterAt resolves the foreground handoff clock in seconds.
// A persisted zero is the person's answer, not an absent value.
func BashBackgroundAfterAt(profileDir string) int {
	if value, ok := persistedInt(profileDir, KeyBashBackgroundAfter); ok && value >= 0 {
		return value
	}
	return DefaultBashBackgroundAfter
}

// A Factory step's commands run with nobody watching, so each one has a hard
// limit: past it the command is killed with its children and the step reads
// that it timed out, never a command left running that the step waits on.
const (
	KeyFactoryCommandTimeout     = "factory.command_timeout_seconds"
	DefaultFactoryCommandTimeout = 600
	FactoryCommandTimeoutHint    = "seconds one command of a Factory step may run before it is stopped and the step reads that it timed out. 0 is the default, ten minutes. A change lands on the next step."
)

// FactoryCommandTimeoutAt resolves a Factory step's command limit in seconds:
// the saved figure when it is positive, else the default.
func FactoryCommandTimeoutAt(profileDir string) int {
	if value, ok := persistedInt(profileDir, KeyFactoryCommandTimeout); ok && value > 0 {
		return value
	}
	return DefaultFactoryCommandTimeout
}

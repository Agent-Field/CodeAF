package factory

import "strings"

const noMeasuredPass = " · completed; no later measured covering pass"

// MissingCheckResults counts only unresolved guard notes. A report's prose,
// a prior round or a successful GitHub check cannot say what ran locally.
func MissingCheckResults(notes []string) int {
	n := 0
	for _, reason := range unresolvedChecks(notes) {
		if strings.HasSuffix(reason, noMeasuredPass) || strings.HasSuffix(reason, " · unknown") {
			n++
		}
	}
	return n
}

// Before path observers, a completed command could have no receipt at all.
// Retain the execution guard's scope through a retry even when the old runner
// or its transcript is unavailable. A measured check missing only its exit
// has an exact argv and directory in the guard itself, even if the more
// detailed receipt fell outside the display limit.
func unmeasuredCommands(notes []string) []string {
	var commands []string
	for _, reason := range unresolvedChecks(notes) {
		if cmd, ok := strings.CutSuffix(reason, noMeasuredPass); ok {
			commands = append(commands, cmd)
		} else if label, ok := strings.CutSuffix(reason, " · unknown"); ok {
			cmd := reason // An unreadable guard must remain a blocker.
			args := checkArgs(label)
			if cwd, ok := checkCwd(label); ok && cwd != "" && len(args) != 0 && label == CheckCommand(args)+" (in "+cwd+")" {
				cmd = "cd " + CheckCommand([]string{cwd}) + " && " + CheckCommand(args)
			}
			commands = append(commands, cmd)
		}
	}
	return commands
}

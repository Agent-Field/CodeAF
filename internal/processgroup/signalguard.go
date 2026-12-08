package processgroup

import "strings"

// ── AN AGENT STOPS ONLY WHAT IT STARTED ────────────────────────────────────
//
// A Factory Task delegate, told to stop its own hung browser command, proposed
// killing pid 54713 — `npm exec playwright install chromium`, thirty hours old,
// from another repository's session — as "the hung job" (t-fl9l). Nothing in
// the engine stood between that proposal and the signal.
//
// So an agent's shell command that signals a process (kill, pkill, killall) is
// read before it runs, and a target that is not the agent's own is refused
// with its pid and what it is. A process is the agent's own when it, or one of
// its ancestors, or the leader of its process group, carries one of the
// agent's markers in its environment: [AgentRunEnv] on every command a session
// runs, the Factory's [StepMarkerEnv] and [JobMarkerEnv], a delegate's
// [RunMarkerEnv]. The marker can follow processes that start a new group or
// session. When the environment check finds no marker, the guard also checks
// the target's group against groups started with one of those marker entries.
// This covers background children whose shell exited and whose environment
// is unreadable.
//
// WHAT IS READ IS WHAT IS WRITTEN. A pid named in the command, a negative
// process group, `-1` (every process the user may signal), and the name or
// pattern pkill and killall match are resolved against the running table,
// past sudo, env, nice, timeout, xargs and a shell's -c. A pid the command
// only computes (`kill $PID`, `kill $(cat pid)`, `… | xargs
// kill`) cannot be known before the command runs and is not judged here.
//
// A PERSON'S OWN COMMAND IS NOT READ. Only the agent's road through a tool
// asks this; a person's `!` command and the engine's own reaping do not.

// AgentRunEnv tags every command one agent runs, with a value that agent (and
// the delegates it hands work to) alone holds, so a signal it sends can be
// checked against what it started ([SignalRefusal]).
const AgentRunEnv = "CODEAF_AGENT_RUN"

// ownershipMarkers are the environment names whose entries say which agent
// started a process.
// A conversation's DID is not one: it outlives the run, and a process the same
// conversation started a day ago in another engine is not this run's.
var ownershipMarkers = []string{AgentRunEnv, StepMarkerEnv, JobMarkerEnv, RunMarkerEnv}

// OwnershipMarkers is the entries of environment that mark an agent's
// processes: the ones [SignalRefusal] counts as the agent's own.
func OwnershipMarkers(environment []string) []string {
	var owned []string
	for _, entry := range environment {
		name, value, ok := strings.Cut(entry, "=")
		if !ok || value == "" {
			continue
		}
		for _, marker := range ownershipMarkers {
			if name == marker {
				owned = append(owned, entry)
			}
		}
	}
	return owned
}

// SignalRefusal reads command for a signal to a process the agent did not
// start, and answers why it may not run; "" when it may. owned are the
// agent's marker entries ([OwnershipMarkers]).
func SignalRefusal(command string, owned []string) string {
	return signalRefusal(command, owned)
}

package processgroup

import (
	"crypto/rand"
	"encoding/hex"
)

// StepMarkerEnv tags every process a Factory step starts, with a value that
// step alone holds ([NewMarker]), so the step's end can find each one again
// ([ReapMarked]).
//
// A PROCESS GROUP DOES NOT HOLD WHAT A STEP STARTS. `npm run dev &`, nohup and
// setsid each leave a server running outside the group once its shell exits:
// jobs 1-3 of the 2026-12-01 dogfood left seven vite servers listening for
// fifty minutes after their Test and Proof steps. The environment goes where
// the group does not, through every fork, exec, nohup and new session, unless
// a program sets out to clear it.
const StepMarkerEnv = "CODEAF_FACTORY_STEP"

// JobMarkerEnv tags the processes of every step in one local drive.
const JobMarkerEnv = "CODEAF_FACTORY_JOB"

// CommandMarkerEnv tags the processes of one shell command run under a hard
// limit (bare's WithCommandLimit), so the limit can end a child that left the
// command's process group, as a browser launcher or a daemonizing script does,
// and not only the group.
const CommandMarkerEnv = "CODEAF_COMMAND"

// NewMarker is a value no other step holds.
func NewMarker() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

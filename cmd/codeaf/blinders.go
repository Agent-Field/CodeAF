package main

import "fmt"

// ── `--blinders` ON `codeaf chat` ─────────────────────────────────────────────
//
// A blinders run is a small, self-contained task run with minimal context and scoped
// tools: no project instructions, no memory, no knowledge, no history of other
// windows, and only the tools the task acts with. The wording of the flag is
// minimalFlagHelp (exec.go), shared with `codeaf exec`.
//
// WHAT THE FLAG IS NOT. It does not touch the approval policy, the spending
// limits, the secret-file fence or what --yolo means, and it never implies
// --yolo. A model that decides not to do something says so and the turn ends;
// nothing here asks it again.
//
// WHAT IT NEEDS FROM THE LAUNCH. The conversation is built in this process
// (a session host or another machine would build its own, with its own memory),
// and it carries no ceiling: --max-hours and --max-cost bound a session that
// carries its own work on, and a blinders run has no goal owner to do that.
//
// The rest of the shape is in internal/session's minimal.go (the page, the belt
// and the gates) and in [openV3ProcessMode] (the stores a process opens).

// checkBlindersLaunch is the one question the launch asks of --blinders run's
// neighbours: it names the pairs that cannot be combined, in the sentence a
// person can act on.
func checkBlindersLaunch(host, at, org string, ceiling bool) error {
	if host != "" || at != "" || org != "" {
		return fmt.Errorf("--blinders builds the conversation in this process; over --host, --at or --org the far machine builds it, so the two cannot be combined")
	}
	if ceiling {
		return fmt.Errorf("--blinders carries no work on by itself, so --max-hours and --max-cost (or CODEAF_MAX_HOURS and CODEAF_MAX_COST) do not apply; leave them off")
	}
	return nil
}

package identity

import (
	"errors"
	"io/fs"
	"os"

	"github.com/Agent-Field/codeaf/internal/inventory/layout"
)

// Pristine says whether the home holds nothing but what starting codeaf makes:
// no chats, no workspaces, no synced cells and no secrets. Such a computer can
// join another identity without losing anything. When in doubt it answers no:
// an entry that [started] does not name counts as use.
func Pristine(home string) (bool, error) {
	// K3: only a missing HOME is pristine. On Windows a file where a folder
	// belongs can also report path-not-found; that nested error must keep data.
	if _, err := os.Stat(home); errors.Is(err, fs.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	used, err := started(home)
	return !used && err == nil, err
}

// started is the whole of what starting codeaf leaves in a home, read off a real
// run: it is the one place that says which files are made again on demand and
// which are the person's. Each name is a glob on one entry, and each entry
// carries its own judge, so a file that is sometimes made by a start and
// sometimes by use (a chat's transcript, the memory graph) is judged by what it
// holds rather than by its name.
var startupRules = rules{
	File: never, DeviceFile: never, legacyKeyFile: never, soloFile: never,
	"vault.enc.lock": never, "pair-sharing.pending": never,
	"config.json": never, "config.json.lock": never, "notices.json": never,
	// The pairing name prompt writes this before checking whether the home can join.
	"device-name":     never,
	"device-name.new": atomicTemp,
	// THE TEMPORARY FILES OF A START'S ATOMIC WRITES ARE NOT WORK. Each is made
	// beside the file it is about to rename into place, so for a few moments a
	// start that is still writing leaves a name nobody declared in the home; a
	// crash between the two leaves it for good. Read off a real start: the
	// identity and device files (.tmp-*), the settings (.config-*.json), the
	// services record, the automations salt, the app's saved state, the model
	// catalog cache and the crew credential digest. The globs only select the
	// rule: [tempName] holds the exact shapes (a random part that is a uint32), so
	// a note a person named `.tmp-notes` is still theirs, and a copy of a file
	// that is judged by what it holds is judged the same way ([contentTemp]).
	".tmp-*":                   atomicTemp,
	".config-*.json":           atomicTemp,
	"model-catalog.json.*":     atomicTemp,
	".crew-credentials-*.json": contentTemp(credentialDigestHistory),
	"teams.json.lock":          never,
	"teams.db.lock":            never,
	"factory-rooms-swept":      never,
	"crew-credentials.json":    credentialDigestHistory,
	"app.lock":                 never,
	"app":                      within(rules{"state.json": appStartupState, "state.json.new": contentTemp(appStartupState)}),
	"services":                 within(rules{"lock": emptyFile, "logs": within(rules{}), "services.json": serviceStartup, ".services-*": contentTemp(serviceStartup)}),
	".codeaf": within(rules{"skills": within(rules{
		"workaf-canvas": within(rules{"SKILL.md": bundledCanvasSkill}),
	})}),
	"model-catalog-*.json": catalogCache, // Provider catalog caches are fetched again on demand.
	"knowledge": within(rules{
		".worker.lock":         never,
		".discovery-asked":     never, // the Memory page asking the worker for a count
		"knowledge.sqlite":     knowledgeStartup,
		"knowledge.sqlite-wal": never, "knowledge.sqlite-shm": never, "knowledge.sqlite-journal": atomicTemp,
	}),
	"catalog.json": never, "model-catalog.json": never, "model-quirks.json": never,
	"credits.json": never, "logs": never, "bin": never, "cache": never,
	"chat.log": never, "cas": empty,
	"graph.db": bareGraph, "graph.db-wal": never, "graph.db-shm": never, "graph.db-journal": atomicTemp,
	"pool": within(rules{
		"doc.json": never, "doc.sig": never, "install": never,
		"meta.json": never, "sweep-last.json": never, "outbox.jsonl": empty,
	}),
	"telemetry": within(rules{"first_run": never, "install_id": never, "notice_seen": never}),
	"v3": within(rules{
		"usage.jsonl.remote-lock": never,
		"factory":                 within(rules{}),
		"automations": within(rules{
			"automations.db":     automationStartup,
			"automations.db-wal": never, "automations.db-shm": never, "automations.db-journal": atomicTemp,
			"clock.lock": never, "clock.log": never, "environment.salt": never, ".salt-*": atomicTemp, "windows": never,
		}),
		"history.jsonl": onlyCommands, "models*.json": pickerCache, "lanes.json": never, "lanes.json.lock": never,
		"lanes.log": never, "lanes": never, // provider facts fetched from the model catalogue, fetched again on demand
		// REMOTE CONTROL'S BOOKKEEPING IS NEVER LOCAL WORK. Watching and typing into
		// a chat from another computer leaves these behind on whichever computer
		// ran it, and none of them is something the person made: the permit book
		// belongs to an identity the join replaces (a book written for another
		// identity is read as the safe default and rewritten), the day's byte
		// count starts again at zero each day, the live door's sockets and pid
		// files are swept when their process is gone, and the view copy is a read-
		// only picture of ANOTHER computer's chat. A home that counted any of them
		// as use would look used the moment a computer was paired and then left
		// alone, and could not join another set of computers without --replace.
		// Anything else in v3/remote (the device key, say) is still use.
		"remote": within(rules{
			"permits.json": never, "permits.json.new": never,
			"budget.json": never, ".budget-*.tmp": never,
		}),
		"live": never, "viewed": never,
		"draft-*.json": untypedDraft, "hosts": never, "standing": never,
		"stores": within(rules{
			"sweep.stamp": never,
			"*":           within(rules{"budget.json": never, "budget.lock": never}),
		}),
		"projects": within(rules{"*": within(rules{"*": withinSession})}),
		// The app opens personal Afi's brain at every start; until Afi has
		// noted, asked or decided something, its tables are empty.
		"afibrain": within(rules{
			"afi-brain.db": afiBrainStartup, "afi-brain.db-wal": never, "afi-brain.db-shm": never, "afi-brain.db-journal": atomicTemp,
		}),
	}),
}

var started = within(startupRules)

// withinSession is one chat folder: its bookkeeping is made again on demand and
// its transcript and memories are the chat itself.
var withinSession = within(rules{
	"meta.json": never, "meta.lock": never, "presence.json": never,
	// An owned chat starts with an empty repository before any request is sent.
	"work": within(rules{".git": unopenedRepository}),
	".cell": within(rules{
		"meta.json": never, "session.json": never, ".furrowpolicy": never,
		"env":            within(rules{layout.File: startupInventory}),
		"memories.jsonl": empty, "transcript.jsonl": noTurns,
	}),
})

package session

import (
	_ "embed"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/Agent-Field/codeaf/internal/exec"
	"github.com/Agent-Field/codeaf/internal/exec/bare"
	"github.com/Agent-Field/codeaf/internal/shell"
)

// ── A SMALL, SELF-CONTAINED TASK, WITH NOTHING ELSE LOADED ──────────────────
//
// `codeaf chat --blinders` opens a conversation whose every turn knows only the
// task it is given: no project instruction files, no memory or knowledge, no
// history of other windows, only the tools the task needs, and no pass that
// asks a model anything the person's own turn did not. It is for work that
// needs no knowledge of the project.
//
// ONE FLAG ON THE CONFIG, READ AT THE PLACES THIS FILE NAMES. Each of them is a
// door the context used to come in through, and each is closed where the
// context would have entered rather than by a second page or a second belt
// maintained beside the real ones:
//
//   - [Config.applyMinimalContext] takes every seam out of the config before the
//     agent is built, so a brain, a shelf, an index, a harness or a delegate
//     that is not there can neither be read nor be advertised (the absence law
//     every conditional family on the belt is built on).
//   - [blindersPage] is the whole of the page: the base identity, the answer
//     sections, the tool lines for the tools that are carried, the project
//     facts and the blinders note. The project's AGENTS.md and CLAUDE.md are not
//     read; [workerFooter] is never called.
//   - [Agent.minimalBelt] is the whole of the belt: read, write, edit and bash
//     with the wrappers they always have, jobs (bash's own companion) and
//     web_fetch. It is an ALLOWLIST: a tool nobody listed here is a tool the
//     blinders does not carry, however the belt grows.
//   - The per-turn notes and the passes that run a model are gated at the
//     call sites that start them ([Config.minimalContext] is read there).
//
// WHAT IT NEVER TOUCHES is what keeps a run safe: the approval policy, the
// spending limits, the secret-file fence, `--yolo`'s meaning. Declining is an
// ordinary ending: the model says so in one sentence and the turn ends, and
// nothing here re-prompts it.

//go:embed prompts/blinders.md
var blindersPrompt string

// minimalContext says whether this config opened as a blinders run. It is a method
// so that every call site reads the same word.
func (c Config) minimalContext() bool { return c.MinimalContext }

// Mark before recording the first turn, even when a populated chat is named.
// Legacy flat transcripts have no session folder and need their own sidecar.
func (c Config) markMinimalContext() error {
	if dir := c.Place.Dir; dir != "" {
		return withMetaLock(dir, func() error {
			meta, err := LoadMeta(dir)
			if err != nil || meta.MinimalContext {
				return err
			}
			if meta.ID == "" {
				meta.ID = c.Place.ID()
			}
			meta.MinimalContext = true
			return saveMetaLocked(dir, meta)
		})
	}
	file, err := os.OpenFile(c.SessionFile+minimalContextSuffix, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return file.Close()
}

const minimalContextSuffix = ".blinders"

func flatMinimalContext(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path + minimalContextSuffix)
	return !os.IsNotExist(err)
}

// minimalContextNote is the one paragraph the blinders page carries in place of
// the project's guidance. It is spelled once, in internal/exec, because
// `codeaf exec --blinders` carries the same words.
const minimalContextNote = exec.MinimalContextNote

// minimalWebFetchDescription is web_fetch's description on a blinders run's belt:
// the ordinary one points at web_search, which a blinders run does not carry.
const minimalWebFetchDescription = "Fetch one web page and return its text, with the markup stripped. Use it on a URL the person gives you. Long pages are truncated and say how much was left behind; the read tool, not this one, is what opens a file on this machine."

// applyMinimalContext takes every seam a blinders run does not use out of the
// config. It runs once, at the top of [newAgent], so nothing below it can see
// a brain, a shelf, an index or a roster to read from or to advertise.
func (c *Config) applyMinimalContext() {
	if !c.MinimalContext {
		return
	}
	// Memory, the skill shelf, the conversation index and the legacy file that
	// would be imported into them.
	c.Memory, c.Skills, c.MemoryIndex = nil, nil, nil
	c.ConversationHistory = nil
	c.MemoryImport = ""
	// Saved programs, recipes, delegates and the machines that run them.
	c.Harnesses, c.HarnessStore, c.RunHarness = nil, nil, nil
	c.OrchestrateRunner = nil
	c.Subharnesses, c.Delegates = nil, nil
	c.SubharnessMemory, c.SubharnessLastRun, c.SubharnessRecordRun = nil, nil, nil
	// Work on a clock, work handed out, and the answers a model was asked for.
	c.Automations, c.StandingOrders = nil, false
	c.QuickTasks, c.Divide = false, false
	// Media, search and accounts. web_fetch (SearchFetcher) is the one reader an
	// blinders keeps; a search back end is a way to look for background.
	c.Media, c.MediaModel = nil, nil
	c.SearchProvider = nil
	c.Connect = nil
	// A name from the first message's words, not from a model's reading of it.
	c.DeterministicNames, c.IntentNames = true, false
}

// minimalBelt is the blinders run's belt, chosen from the one the conversation builds
// (composeBelt hands it the wrapped file tools): read, write, edit and bash,
// then jobs, then web_fetch where a fetcher is wired.
//
// THE SHELF IS CLEARED AND NOTHING IS APPENDED AFTERWARD: a belt narrowed on
// purpose is not widened again by a capability loader, a client door or an
// account that connects later ([Agent.clearShelf]).
func (a *Agent) minimalBelt(tools []bare.Tool) []bare.Tool {
	a.clearShelf()
	kept := make([]bare.Tool, 0, 6)
	for _, tool := range tools {
		switch tool.Name {
		case "read", "write", "edit", "bash":
			kept = append(kept, tool)
		}
	}
	kept = append(kept, a.jobsTool())
	if fetcher := a.config.SearchFetcher; fetcher != nil {
		fetch := a.webFetchTool(fetcher)
		fetch.Description = minimalWebFetchDescription
		kept = append(kept, fetch)
	}
	return kept
}

// blindersPage is the whole system prompt of a blinders run.
//
// THE ANSWER SECTIONS ARE CUT FROM THE WORKING PAGE rather than written twice,
// so the blinders answers the way every other conversation does and the two
// cannot drift ([pageSection]). The tool lines name only what [Agent.minimalBelt]
// carries, and web_fetch's only where a fetcher is wired. The attribution law
// is kept as it is for any page that can run git: a blinders run does not change
// whose name a commit is signed in.
func blindersPage(config Config, now time.Time) string {
	var out strings.Builder
	intro, _, _ := strings.Cut(blindersPrompt, "\n# ")
	out.WriteString(strings.TrimRight(intro, "\n"))
	for _, heading := range []string{"When working on code", "The answer", "Answer or change", "When corrected", "Messages from codeaf"} {
		if section := pageSection(systemPrompt, heading); section != "" {
			out.WriteString("\n\n")
			out.WriteString(section)
		}
	}
	tools := !config.promptProfile().chat()
	if tools {
		names := "`read`, `write`, `edit`, `bash` and `jobs`"
		if config.SearchFetcher != nil {
			names = "`read`, `write`, `edit`, `bash`, `jobs` and `web_fetch`"
		}
		out.WriteString("\n\n# Tools\nYou carry " + names + ", and nothing else.\n")
		_, body, _ := strings.Cut(pageSection(blindersPrompt, "Tools"), "\n")
		out.WriteString(body)
		if config.SearchFetcher != nil {
			out.WriteString("\n- `web_fetch` reads one page from a URL the person gives you.")
		}
		if fact := attributionFact(config); fact != "" {
			out.WriteString("\n")
			out.WriteString(fact)
		}
	}
	out.WriteString("\n\n# Project\n")
	fmt.Fprintf(&out, "- Workstation: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&out, "- Working directory: %s\n", config.Workspace)
	if tools {
		out.WriteString(shell.PromptFact())
	}
	out.WriteString(nowLine(now))
	out.WriteString("\n")
	out.WriteString(minimalContextNote)
	out.WriteString("\n")
	return out.String()
}

// attributionFact is the attribution law as the working page words it for this
// config, found by its text rather than by its place in the table.
func attributionFact(config Config) string {
	for _, fact := range beltFacts {
		if fact.present != "- "+exec.AttributionLaw {
			continue
		}
		return renderBeltFacts(config, []beltFact{fact}, "\n")
	}
	return ""
}

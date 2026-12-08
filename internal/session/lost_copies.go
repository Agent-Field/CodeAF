package session

// A WORKING COPY IN A TEMPORARY FOLDER CAN BE GONE WHEN THE CONVERSATION COMES
// BACK, AND THE CONVERSATION IS TOLD SO BEFORE IT WORKS, NOT HALFWAY THROUGH.
//
// ── THE RUN THIS WAS WRITTEN FROM ──
//
// An agent working a task cloned the repository into /tmp/codeaf1066 on
// 2026-11-23, pushed a branch and opened its pull request from there, and was
// cut off. Fifteen days later the person asked about the task. The agent went
// straight back to /tmp/codeaf1066, ran `make` and found the Makefile gone,
// then `git status` and found no .git: only AGENTS.md and internal/ were left.
// It told the person "the app close scraped my clone". Nothing in codeaf
// touched that folder. /tmp is the operating system's to clear: on macOS the
// daily clean-up removes files nobody has read for three days and a restart
// empties it, which is exactly why some files of the clone survived and others
// did not.
//
// So A PERSON'S TURN OPENS ON WHAT IS ALREADY LOST ([Agent.lostCopyNote]): the
// folders under a temporary root that this conversation used as a git
// checkout, read from its own earlier commands, are looked at when the person
// next speaks, and one that is missing or has lost its .git is named in the
// turn, with where to make a fresh copy. Each folder is named once per process,
// so a conversation that has already been told is not told on every turn.
//
// NOTHING RIDES THE PAGE. A standing line telling every agent to keep copies
// out of /tmp would cost every prompt of every conversation for the rare one
// that clones there, and the prefix budget only ever comes down; the note costs
// nothing until a copy is actually lost, which is the one moment it matters.
//
// It reads the journal's own commands and the disk, and nothing else: no record
// is kept, so a conversation from an older build is covered the same way.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// tempCopiesMost bounds how many folders one look reads, so a conversation that
// cloned into /tmp a hundred times costs a hundred Lstats at most once.
const tempCopiesMost = 16

// tempCopyUse finds an absolute folder a command changed into or pointed git
// at: `cd /tmp/x`, `cd "/tmp/x"`, `git -C /tmp/x`.
var tempCopyUse = regexp.MustCompile(`(?:^|[\s;&|(])(?:cd|git\s+-C)\s+["']?(/[^\s"';&|)]+)`)

// copyTempRoots are the temporary roots a copy may sit under, each spelled the ways
// a command may spell it (macOS reaches /tmp and $TMPDIR through /private).
func copyTempRoots() []string {
	var roots []string
	add := func(p string) {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" || p == "/" || p == "." {
			return
		}
		for _, have := range roots {
			if have == p {
				return
			}
		}
		roots = append(roots, p)
	}
	for _, root := range []string{"/tmp", os.TempDir()} {
		add(root)
		if real, err := filepath.EvalSymlinks(root); err == nil {
			add(real)
		}
		if rest, ok := strings.CutPrefix(filepath.Clean(root), "/private/"); ok {
			add("/" + rest)
		} else {
			add("/private" + filepath.Clean(root))
		}
	}
	return roots
}

// tempCopyFolder is the folder directly under a temporary root that path lies
// in, or "" when path is not under one. A command that worked in
// /tmp/codeaf1066/internal used the copy /tmp/codeaf1066.
func tempCopyFolder(path string, roots []string) string {
	path = filepath.Clean(path)
	for _, root := range roots {
		rest, ok := strings.CutPrefix(path, root+string(filepath.Separator))
		if !ok || rest == "" {
			continue
		}
		first, _, _ := strings.Cut(rest, string(filepath.Separator))
		if first == "" || first == "." || first == ".." {
			continue
		}
		return filepath.Join(root, first)
	}
	return ""
}

// tempWorkingCopies is every folder under a temporary root that the
// conversation's own shell commands used as a git checkout, in the order they
// were first used: a command that changed into it, or pointed git at it, and
// ran git. A folder only read from, or only written to, is not a checkout this
// conversation keeps coming back to.
func tempWorkingCopies(messages []ai.Message, roots []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, message := range messages {
		if message.Role != "assistant" {
			continue
		}
		for _, call := range message.ToolCalls {
			if call.Function.Name != "bash" {
				continue
			}
			var args struct {
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil || !strings.Contains(args.Command, "git ") {
				continue
			}
			for _, match := range tempCopyUse.FindAllStringSubmatch(args.Command, -1) {
				folder := tempCopyFolder(match[1], roots)
				if folder == "" || seen[folder] {
					continue
				}
				seen[folder] = true
				out = append(out, folder)
				if len(out) == tempCopiesMost {
					return out
				}
			}
		}
	}
	return out
}

// lostCopies is the folders among copies that no longer hold a git checkout:
// gone, or still there without their .git (a clean-up that removed some files
// and not others leaves exactly that).
func lostCopies(copies []string) []string {
	var lost []string
	for _, folder := range copies {
		if _, err := os.Lstat(filepath.Join(folder, ".git")); err != nil {
			lost = append(lost, folder)
		}
	}
	return lost
}

// lostCopyWords is the note a turn opens on for lost, or "" for none.
func lostCopyWords(lost []string, workspace string) string {
	if len(lost) == 0 {
		return ""
	}
	where := "the working directory"
	if w := strings.TrimSpace(workspace); w != "" {
		where = "the working directory (" + w + ")"
	}
	subject, verb := "A working copy this conversation used earlier is", "it is"
	if len(lost) > 1 {
		subject, verb = "Working copies this conversation used earlier are", "they are"
	}
	return "Note from codeaf: " + subject + " no longer a git checkout: " + strings.Join(lost, ", ") +
		" (gone, or left without its .git). " + strings.ToUpper(verb[:1]) + verb[1:] +
		" in a temporary folder, which the operating system clears. Do not work from what is left there: make a fresh copy in " +
		where + " before you go on, and tell the person the earlier copy was lost. Work you pushed is still on the remote."
}

// lostCopyNote is the note for this turn: the temporary working copies this
// conversation used that are lost now and that this process has not named yet.
// "" for none, which is every turn of a conversation that never used /tmp.
func (a *Agent) lostCopyNote() string {
	a.mu.Lock()
	messages := append([]ai.Message(nil), a.messages...)
	a.mu.Unlock()
	copies := tempWorkingCopies(messages, copyTempRoots())
	if len(copies) == 0 {
		return ""
	}
	lost := lostCopies(copies)
	if len(lost) == 0 {
		return ""
	}
	a.mu.Lock()
	var fresh []string
	for _, folder := range lost {
		if a.lostCopiesSaid[folder] {
			continue
		}
		if a.lostCopiesSaid == nil {
			a.lostCopiesSaid = map[string]bool{}
		}
		a.lostCopiesSaid[folder] = true
		fresh = append(fresh, folder)
	}
	a.mu.Unlock()
	return lostCopyWords(fresh, a.config.Workspace)
}

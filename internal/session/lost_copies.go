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
// A COPY THE CONVERSATION REMOVED ITSELF IS NOT LOST, AND A FOLDER THAT ONLY
// HELD A CLONE IS NOT A CHECKOUT. Each command is followed through its own
// `cd`s: only a git command that works inside a checkout marks the folder it ran
// in, so `cd /tmp/work && git clone … repo` watches /tmp/work/repo once it is
// worked in, never /tmp/work; and a later `rm -r` of the folder, or of one above
// it, drops it, until the conversation works there again.
//
// A FOLDER THAT NEVER WAS A CHECKOUT IS NOT LOST EITHER. A git command whose
// answer says "not a git repository" found no .git where it ran, so it marks
// nothing: `cd /tmp/scratch && git status` in a plain folder is not a copy that
// later lost its .git. The answer is the conversation's own record of what the
// disk held then, and it outlives the process, as the clean-up it is read
// against does.
//
// It reads the journal's own commands, their answers and the disk, and
// nothing else: no record is kept, so a conversation from an older build is
// covered the same way. A turn reads only the messages added since the last
// one ([copyScan]), and the history again from its start only when it was
// rewritten (compacted, rewound). A folder counts as said only once the turn
// that names it is accepted: a refused turn names it again next time.

import (
	"encoding/json"
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"

	"github.com/Agent-Field/agentfield/sdk/go/ai"
)

// tempCopiesMost bounds how many folders one look reads, so a conversation that
// cloned into /tmp a hundred times costs a hundred Lstats at most once.
const tempCopiesMost = 16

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

// tempRootOf is the temporary root path lies under, or "" when it lies under
// none (a root itself is not a copy).
func tempRootOf(path string, roots []string) string {
	path = filepath.Clean(path)
	for _, root := range roots {
		if rest, ok := strings.CutPrefix(path, root+string(filepath.Separator)); ok && rest != "" {
			return root
		}
	}
	return ""
}

// shellWords splits one simple command into its words, honouring single and
// double quotes, which is all the agents' own commands use for paths.
func shellWords(segment string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	inWord := false
	for _, r := range segment {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words
}

// shellSegments splits a command line into its simple commands, in order, at
// &&, ||, ;, | and new lines, and drops a subshell's parentheses.
func shellSegments(command string) []string {
	for _, sep := range []string{"&&", "||", ";", "|", "\n"} {
		command = strings.ReplaceAll(command, sep, "\x00")
	}
	var out []string
	for _, segment := range strings.Split(command, "\x00") {
		segment = strings.TrimSpace(strings.Trim(strings.TrimSpace(segment), "()"))
		if segment != "" {
			out = append(out, segment)
		}
	}
	return out
}

// gitMakesNoCheckout are the git commands that run anywhere without working in
// a checkout: `cd /tmp/work && git clone … repo` makes /tmp/work/repo and
// leaves /tmp/work a plain folder.
var gitMakesNoCheckout = map[string]bool{"clone": true, "init": true, "ls-remote": true, "config": true, "version": true, "help": true, "--version": true, "--help": true}

// copyEvent is one thing a command did to a folder: worked in it as a git
// checkout, or removed it.
type copyEvent struct {
	path    string
	removed bool
}

// copyEvents reads one command line in order, following its working folder
// through `cd`, and returns every git command that worked in a checkout (the
// folder it ran in, or the one `git -C` named) and every `rm -r` target, each
// as an absolute path. A relative path with no known working folder is skipped.
func copyEvents(command string) []copyEvent {
	var events []copyEvent
	cwd := ""
	resolve := func(path string) string {
		switch {
		case filepath.IsAbs(path):
			return filepath.Clean(path)
		case cwd != "" && path != "" && path != "-" && !strings.HasPrefix(path, "~") && !strings.HasPrefix(path, "$"):
			return filepath.Join(cwd, path)
		}
		return ""
	}
	for _, segment := range shellSegments(command) {
		words := shellWords(segment)
		for len(words) > 0 && strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "-") {
			words = words[1:] // GIT_TERMINAL_PROMPT=0 git …
		}
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "cd":
			if len(words) > 1 {
				cwd = resolve(words[1])
			} else {
				cwd = ""
			}
		case "git":
			at, i := cwd, 1
			for i < len(words) && strings.HasPrefix(words[i], "-") {
				if words[i] == "-C" && i+1 < len(words) {
					at = resolve(words[i+1])
					i++
				} else if words[i] == "-c" && i+1 < len(words) {
					i++
				}
				i++
			}
			if i < len(words) && !gitMakesNoCheckout[words[i]] && at != "" {
				events = append(events, copyEvent{path: at})
			}
		case "rm":
			recursive := false
			var targets []string
			for _, word := range words[1:] {
				if strings.HasPrefix(word, "--") {
					recursive = recursive || word == "--recursive"
				} else if strings.HasPrefix(word, "-") {
					recursive = recursive || strings.ContainsAny(word, "rR")
				} else if path := resolve(word); path != "" {
					targets = append(targets, path)
				}
			}
			if recursive {
				for _, path := range targets {
					events = append(events, copyEvent{path: path, removed: true})
				}
			}
		}
	}
	return events
}

// insideFolder reports whether path is folder or lies inside it.
func insideFolder(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, folder+string(filepath.Separator))
}

// notACheckout is git's own word when it finds no .git where it runs.
const notACheckout = "not a git repository"

// copyScan is what has been read of a conversation's own commands: the
// folders under a temporary root it worked in as a git checkout, in the order
// they were first used, and which of them it removed itself after it last
// worked there. read takes only messages it has not read, so a person's turn
// costs the messages added since the last one.
type copyScan struct {
	// upTo is how many messages have been read, and last a print of the last
	// of them: a history that no longer holds that message there was
	// rewritten (compacted, rewound) and is read again from its start.
	upTo int
	last uint64
	// order and removed are the folders as [tempWorkingCopies] answers them.
	order   []string
	removed map[string]bool
	// parsed counts the commands decoded, which is the work a look costs.
	parsed int
}

// messagePrint tells one message from another cheaply: its role, its tool
// calls' ids, the call it answers and its words.
func messagePrint(m ai.Message) uint64 {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(m.Role + "\x00" + m.ToolCallID + "\x00"))
	for _, call := range m.ToolCalls {
		_, _ = hash.Write([]byte(call.ID + "\x00"))
	}
	_, _ = hash.Write([]byte(messageContentText(m)))
	return hash.Sum64()
}

// copyCall reports whether call is a shell command that may work in or remove
// a folder; only those are decoded.
func copyCall(call ai.ToolCall) bool {
	return call.Function.Name == "bash" && (strings.Contains(call.Function.Arguments, "git") || strings.Contains(call.Function.Arguments, "rm "))
}

// read takes the messages added since the last read. With whole false (a
// person's turn) an assistant message at the end whose commands have not all
// answered yet is left for the next read: its answers say whether git found a
// checkout. With whole true everything is read, and a command with no answer
// counts as one that did not fail.
func (s *copyScan) read(messages []ai.Message, roots []string, whole bool) {
	if s.upTo > len(messages) || (s.upTo > 0 && messagePrint(messages[s.upTo-1]) != s.last) {
		*s = copyScan{parsed: s.parsed}
	}
	fresh := messages[s.upTo:]
	answers := map[string]string{}
	asked := map[string]bool{}
	for _, message := range fresh {
		switch message.Role {
		case "assistant":
			for _, call := range message.ToolCalls {
				if copyCall(call) {
					asked[call.ID] = true
				}
			}
		case "tool":
			if asked[message.ToolCallID] {
				answers[message.ToolCallID] = messageContentText(message)
			}
		}
	}
	end := len(fresh)
	if !whole {
		tail := len(fresh) - 1
		for tail >= 0 && fresh[tail].Role == "tool" {
			tail--
		}
		if tail >= 0 && fresh[tail].Role == "assistant" {
			for _, call := range fresh[tail].ToolCalls {
				if _, answered := answers[call.ID]; copyCall(call) && !answered {
					end = tail
					break
				}
			}
		}
	}
	for _, message := range fresh[:end] {
		if message.Role != "assistant" {
			continue
		}
		for _, call := range message.ToolCalls {
			if !copyCall(call) {
				continue
			}
			var args struct {
				Command string `json:"command"`
			}
			s.parsed++
			if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
				continue
			}
			found := !strings.Contains(answers[call.ID], notACheckout)
			for _, event := range copyEvents(args.Command) {
				if tempRootOf(event.path, roots) == "" || (!event.removed && !found) {
					continue
				}
				s.apply(event)
			}
		}
	}
	s.upTo += end
	if s.upTo > 0 {
		s.last = messagePrint(messages[s.upTo-1])
	}
}

// apply records one event: a folder worked in, or a folder removed with
// every copy inside it.
func (s *copyScan) apply(event copyEvent) {
	if s.removed == nil {
		s.removed = map[string]bool{}
	}
	if event.removed {
		for _, path := range s.order {
			if insideFolder(path, event.path) {
				s.removed[path] = true
			}
		}
		return
	}
	if _, known := s.removed[event.path]; !known {
		s.order = append(s.order, event.path)
	}
	s.removed[event.path] = false
}

// copies is the folders worked in and not removed since, at most
// [tempCopiesMost].
func (s *copyScan) copies() []string {
	var out []string
	for _, path := range s.order {
		if s.removed[path] {
			continue
		}
		out = append(out, path)
		if len(out) == tempCopiesMost {
			break
		}
	}
	return out
}

// tempWorkingCopies is every folder under a temporary root that the
// conversation's own shell commands worked in as a git checkout, in the order
// they were first used, leaving out a folder the conversation itself removed
// after it last worked there: its own clean-up is not a loss. A folder only
// read from, only cloned into, or where git said it was not a checkout, is
// not a checkout it keeps coming back to.
func tempWorkingCopies(messages []ai.Message, roots []string) []string {
	var scan copyScan
	scan.read(messages, roots, true)
	return scan.copies()
}

// lostCopies is the copies that are no longer inside a git checkout: neither the
// folder nor a folder above it (short of its temporary root) holds a .git. A
// lost copy inside another lost copy is named by the outer one only.
func lostCopies(copies []string, roots []string) []string {
	var lost []string
	for _, folder := range copies {
		root := tempRootOf(folder, roots)
		checkout := false
		for dir := folder; root != "" && dir != root && insideFolder(dir, root); dir = filepath.Dir(dir) {
			if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
				checkout = true
				break
			}
		}
		if !checkout {
			lost = append(lost, folder)
		}
	}
	var out []string
	for _, folder := range lost {
		inner := false
		for _, other := range lost {
			if other != folder && insideFolder(folder, other) {
				inner = true
				break
			}
		}
		if !inner {
			out = append(out, folder)
		}
	}
	return out
}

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

// lostCopyNote is the note for this turn and the folders it names: the
// temporary working copies this conversation used that are lost now and that
// this process has not named yet. "" for none, which is every turn of a
// conversation that never used /tmp. The folders count as said only once the
// turn carrying the note is accepted ([Agent.lostCopiesSaidLocked]).
func (a *Agent) lostCopyNote() (string, []string) {
	roots := copyTempRoots()
	a.mu.Lock()
	a.lostCopyScan.read(a.messages, roots, false)
	copies := a.lostCopyScan.copies()
	a.mu.Unlock()
	if len(copies) == 0 {
		return "", nil
	}
	lost := lostCopies(copies, roots)
	if len(lost) == 0 {
		return "", nil
	}
	a.mu.Lock()
	var fresh []string
	for _, folder := range lost {
		if !a.lostCopiesSaid[folder] {
			fresh = append(fresh, folder)
		}
	}
	a.mu.Unlock()
	return lostCopyWords(fresh, a.config.Workspace), fresh
}

// lostCopiesSaidLocked records that the turn naming folders was accepted, so
// no later turn of this process names them again. The caller holds a.mu.
func (a *Agent) lostCopiesSaidLocked(folders []string) {
	if len(folders) == 0 {
		return
	}
	if a.lostCopiesSaid == nil {
		a.lostCopiesSaid = map[string]bool{}
	}
	for _, folder := range folders {
		a.lostCopiesSaid[folder] = true
	}
}

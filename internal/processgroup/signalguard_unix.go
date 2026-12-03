//go:build !windows

package processgroup

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/Agent-Field/codeaf/internal/approval"
)

func signalRefusal(command string, owned []string, depth int) string {
	var table *processTable
	load := func() *processTable {
		if table == nil {
			table = readProcessTable()
		}
		return table
	}
	for _, words := range approval.CommandWords(command) {
		words = withoutPrefixes(words)
		if len(words) == 0 {
			continue
		}
		var why string
		switch path.Base(words[0]) {
		case "kill":
			why = killRefusal(words, owned, load)
		case "pkill":
			why = matchRefusal(words, owned, load, true)
		case "killall":
			why = matchRefusal(words, owned, load, false)
		}
		if why != "" {
			return why
		}
		if depth < 3 {
			for _, word := range words[1:] {
				if strings.ContainsAny(word, " \t\n;|&") {
					if why := signalRefusal(word, owned, depth+1); why != "" {
						return why
					}
				}
			}
		}
	}
	return ""
}

// withoutPrefixes drops what runs a command rather than being it: sudo, env
// and its assignments, nohup, exec, command, builtin, timeout and its length.
func withoutPrefixes(words []string) []string {
	for len(words) > 0 {
		switch path.Base(words[0]) {
		case "sudo", "doas", "nohup", "exec", "command", "builtin", "setsid", "nice":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
		case "env":
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) {
				words = words[1:]
			}
		case "timeout":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
			if len(words) > 0 {
				words = words[1:]
			}
		default:
			if strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "=") {
				words = words[1:]
				continue
			}
			return words
		}
	}
	return words
}

// killRefusal reads `kill [-s SIG | -n NUM | -SIG | -NUM] [--] target…`.
func killRefusal(words []string, owned []string, load func() *processTable) string {
	var targets []string
	options, signalled := true, false
	for i := 1; i < len(words); i++ {
		arg := words[i]
		if options {
			switch {
			case arg == "--":
				options = false
				continue
			case arg == "-l" || arg == "-L" || arg == "--list" || arg == "--table":
				return ""
			case arg == "-s" || arg == "-n" || arg == "--signal":
				i++
				signalled = true
				continue
			case strings.HasPrefix(arg, "-") && (!isNumber(arg) || !signalled):
				// -KILL, -SIGTERM, --signal=…, and the first -NUM (`kill -9 pid`).
				signalled = true
				continue
			}
		}
		targets = append(targets, arg)
	}
	for _, target := range targets {
		if target == "-1" {
			return "Refused: `kill -1` signals every process you may signal, not only the ones this agent started. Name the pids this agent started."
		}
		number, err := strconv.Atoi(target)
		if err != nil || number == 0 {
			// A job spec (%1), a variable or a substitution: not known here.
			continue
		}
		t := load()
		if number < 0 {
			for _, p := range t.members(-number) {
				if !t.owns(p, owned) {
					return refusalFor("kill "+target, p, t)
				}
			}
			continue
		}
		if t.exists(number) && !t.owns(number, owned) {
			return refusalFor("kill "+target, number, t)
		}
	}
	return ""
}

func isNumber(word string) bool {
	_, err := strconv.Atoi(word)
	return err == nil
}

// matchRefusal reads pkill (a pattern, -f for the whole command line, -x for
// an exact match) and killall (names, -r for a pattern), and refuses when any
// process they would match is not the agent's.
func matchRefusal(words []string, owned []string, load func() *processTable, pkill bool) string {
	full, exact, fold, regex := false, !pkill, false, pkill
	valued := map[string]bool{"-s": true, "--signal": true, "-u": true, "-U": true, "-g": true, "-G": true, "-P": true, "-t": true, "--parent": true, "--session": true, "--euid": true, "--uid": true, "--pgroup": true, "--group": true, "--terminal": true, "--ns": true, "--nslist": true, "-o": !pkill, "-y": !pkill, "--older-than": true, "--younger-than": true}
	var patterns []string
	for i := 1; i < len(words); i++ {
		arg := words[i]
		switch {
		case valued[arg]:
			i++
		case arg == "-f" || arg == "--full":
			full = true
		case arg == "-x" || arg == "--exact":
			exact = true
		case arg == "-i" || arg == "--ignore-case" || arg == "-I":
			fold = pkill || arg == "-I"
		case arg == "-r" || arg == "--regexp":
			regex = true
		case strings.HasPrefix(arg, "-") && len(arg) > 1:
			for _, flag := range arg[1:] {
				switch flag {
				case 'f':
					full = full || pkill
				case 'x':
					exact = true
				}
			}
		default:
			patterns = append(patterns, arg)
		}
	}
	verb := "killall"
	if pkill {
		verb = "pkill"
	}
	t := load()
	for _, pattern := range patterns {
		expr := regexp.QuoteMeta(pattern)
		if regex {
			expr = pattern
		}
		if exact {
			expr = "^(?:" + expr + ")$"
		}
		if fold {
			expr = "(?i)" + expr
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return fmt.Sprintf("Refused: %s %s could not be read, so what it would stop is not known. Name the pids this agent started.", verb, pattern)
		}
		for _, p := range t.pids {
			if p == t.self {
				continue
			}
			subject := t.name(p)
			if full {
				subject = t.commandLine(p)
			}
			if subject != "" && re.MatchString(subject) && !t.owns(p, owned) {
				return refusalFor(verb+" "+pattern, p, t)
			}
		}
	}
	return ""
}

func refusalFor(command string, pid int, t *processTable) string {
	what := t.commandLine(pid)
	if len(what) > 120 {
		what = what[:120] + "…"
	}
	if what == "" {
		what = "a process"
	}
	return fmt.Sprintf("Refused: `%s` would signal pid %d (%s), which this agent did not start. An agent may stop only processes it started; if this one must stop, tell the person what it is and let them stop it.", command, pid, what)
}

// processTable is the running processes, read once per command: pids are
// this user's, which are all pkill and killall may reach.
type processTable struct {
	self   int
	pids   []int
	parent map[int]int
	group  map[int]int
	names  map[int]string
	lines  map[int]string
}

func readProcessTable() *processTable {
	t := &processTable{self: os.Getpid(), parent: map[int]int{}, group: map[int]int{}, names: map[int]string{}, lines: map[int]string{}}
	for _, row := range processRelations() {
		t.parent[row.pid], t.group[row.pid] = row.parent, row.group
	}
	t.pids = ownProcesses()
	return t
}

func (t *processTable) exists(pid int) bool { _, ok := t.parent[pid]; return ok }

// members is process group pgid's processes.
func (t *processTable) members(pgid int) []int {
	var out []int
	for pid, group := range t.group {
		if group == pgid {
			out = append(out, pid)
		}
	}
	return out
}

// owns walks pid, its ancestors and its group leader for one of owned.
func (t *processTable) owns(pid int, owned []string) bool {
	if len(owned) == 0 {
		return false
	}
	seen := map[int]bool{}
	for p := pid; p > 1 && !seen[p] && len(seen) < 128; p = t.parent[p] {
		seen[p] = true
		if t.marked(p, owned) {
			return true
		}
		if leader := t.group[p]; leader > 1 && leader != p && t.marked(leader, owned) {
			return true
		}
	}
	return false
}

func (t *processTable) marked(pid int, owned []string) bool {
	for _, entry := range owned {
		if processHasMarker(pid, entry) {
			return true
		}
	}
	return false
}

func (t *processTable) name(pid int) string {
	if name, ok := t.names[pid]; ok {
		return name
	}
	name, line := processCommand(pid)
	t.names[pid], t.lines[pid] = name, line
	return name
}

func (t *processTable) commandLine(pid int) string {
	if line, ok := t.lines[pid]; ok {
		return line
	}
	t.name(pid)
	return t.lines[pid]
}

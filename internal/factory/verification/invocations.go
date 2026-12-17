package verification

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Agent-Field/codeaf/internal/approval"
)

// One vocabulary drives both exit observers and journal/reporting recognition.
// The final * admits named verification scripts, not arbitrary npm run commands.
var checkInvocations = [][]string{
	{"go", "test"}, {"go", "vet"}, {"pytest"}, {"pip-audit"}, {"govulncheck"}, {"trivy"},
	{"python", "-m", "pytest"}, {"python3", "-m", "pytest"},
	{"python", "-m", "pip_audit"}, {"python3", "-m", "pip_audit"},
	{"cargo", "test"}, {"cargo", "check"}, {"cargo", "clippy"}, {"golangci-lint", "run"},
}

func init() {
	for _, p := range []string{"npm", "pnpm", "yarn"} {
		for _, s := range []string{"test*", "audit", "lint*", "typecheck*", "check*", "build*"} {
			checkInvocations = append(checkInvocations, []string{p, s}, []string{p, "run", s})
		}
	}
}
func checkWords(words []string) bool {
	words = checkProgramWords(words)
	if len(words) == 0 {
		return false
	}
	for _, rule := range checkInvocations {
		if len(words) < len(rule) {
			continue
		}
		matches := true
		for i, want := range rule {
			got := words[i]
			if i == 0 {
				got = filepath.Base(got)
			}
			if strings.HasSuffix(want, "*") {
				matches = matches && strings.HasPrefix(got, strings.TrimSuffix(want, "*"))
			} else {
				matches = matches && got == want
			}
		}
		if matches {
			return true
		}
	}
	return false
}

// Package-manager selection flags precede the verb in ordinary workspace
// commands. They remain in the receipt's exact argv and identity; this helper
// only finds the verb, never equates different workspaces or configurations.
func checkProgramWords(words []string) []string {
	if len(words) == 0 {
		return words
	}
	switch filepath.Base(words[0]) {
	case "npm", "pnpm", "yarn":
	default:
		return words
	}
	program := words[0]
	i := 1
	for i < len(words) {
		s := words[i]
		switch s {
		case "--filter", "--dir", "-C", "--prefix", "--cwd", "--workspace", "-w":
			if i+1 >= len(words) {
				return nil
			}
			i += 2
			continue
		case "--recursive", "-r", "--silent", "--offline", "--frozen-lockfile":
			i++
			continue
		}
		if strings.HasPrefix(s, "--filter=") || strings.HasPrefix(s, "--dir=") || strings.HasPrefix(s, "--prefix=") || strings.HasPrefix(s, "--cwd=") || strings.HasPrefix(s, "--workspace=") || (strings.HasPrefix(s, "--config.") && strings.Contains(s, "=")) {
			i++
			continue
		}
		break
	}
	return append([]string{program}, words[i:]...)
}

// A literal program can be quoted. When the rest contains shell expansions
// or redirections, keep the conservative classifier for the leading words.
func invocationWords(command string) []string {
	words, literal := literalPrefix(command)
	if !literal && !checkWords(withoutAssignments(words)) {
		words = strings.Fields(command)
	}
	return withoutAssignments(words)
}

func withoutAssignments(words []string) []string {
	for len(words) > 0 && assignment.MatchString(words[0]) {
		words = words[1:]
	}
	return words
}

// Bash can name a function after a literal path. Only generate a definition
// for names made entirely of safe identifier/path bytes. Never put arguments,
// shell syntax or an arbitrary quoted path in eval. The wrapper lives in this
// shell only and calls exactly that executable, including a venv interpreter.
var literalPathName = regexp.MustCompile("^[a-zA-Z0-9_./+@][a-zA-Z0-9_./+@-]*$")

func pathObservers(command string) string {
	var out strings.Builder
	seen := map[string]bool{}
	for _, part := range approval.SplitBashCommand(command) {
		words := invocationWords(part.Command)
		if !checkWords(words) {
			continue
		}
		name := words[0]
		if seen[name] || !strings.Contains(name, "/") || !literalPathName.MatchString(name) {
			continue
		}
		seen[name] = true
		out.WriteString(observerWrapper(name))
	}
	return out.String()
}

// CheckCommand recognizes executable checks, never quoted mentions in prose.
func CheckCommand(command string) bool {
	for _, part := range approval.SplitBashCommand(command) {
		if checkWords(invocationWords(part.Command)) {
			return true
		}
	}
	return false
}

func observerWrapper(name string) string {
	return fmt.Sprintf("eval '%s() { if _codeaf_is_check %s \"$@\"; then _codeaf_check %s \"$@\"; else command %s \"$@\"; fi; }'\n", name, filepath.Base(name), name, name)
}

func observerFunctions() string {
	var patterns []string
	programs := map[string]bool{}
	for _, rule := range checkInvocations {
		programs[rule[0]] = true
		pattern := strings.Join(rule, ":")
		if len(rule) < 3 {
			pattern += ":*"
		}
		patterns = append(patterns, pattern)
	}
	script := `_codeaf_is_check() {
 local _codeaf_program="$1"
 shift
 case "$_codeaf_program" in npm|pnpm|yarn)
  while [ "$#" -gt 0 ]; do
   case "$1" in
    --filter|--dir|-C|--prefix|--cwd|--workspace|-w) [ "$#" -gt 1 ] || return 1; shift 2;;
    --recursive|-r|--silent|--offline|--frozen-lockfile|--filter=*|--dir=*|--prefix=*|--cwd=*|--workspace=*|--config.*=*) shift;;
    *) break;;
   esac
  done;;
 esac
 case "$_codeaf_program:${1-}:${2-}" in ` + strings.Join(patterns, "|") + ") return 0;; *) return 1;; esac; }\n"
	names := make([]string, 0, len(programs))
	for p := range programs {
		names = append(names, p)
	}
	sort.Strings(names)
	// Each wrapper goes through eval. A program name such as golangci-lint is
	// no POSIX function name, and a shell without bash parses this whole
	// bash-only block even though it never runs it.
	for _, p := range names {
		script += observerWrapper(p)
	}
	return script + "export -f _codeaf_is_check _codeaf_check _codeaf_worktree_state _codeaf_clean_detached_base " + strings.Join(names, " ") + "\n"
}

func observerNames() string {
	names := []string{"_codeaf_is_check", "_codeaf_check", "_codeaf_worktree_state", "_codeaf_clean_detached_base"}
	seen := map[string]bool{}
	for _, rule := range checkInvocations {
		if !seen[rule[0]] {
			names = append(names, rule[0])
			seen[rule[0]] = true
		}
	}
	return strings.Join(names, " ")
}
